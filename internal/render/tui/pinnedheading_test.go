package tui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A table taller than its pane kept its headings at the top of the answer, so
// a page down opened on the middle of a row with nothing saying which column
// was which, and in a list drawn as records the selected record's name went
// above the pane with its fields still on it.

// tallTable is a model on a result that is one table of n rows from a
// capability with no actions, whose rows the cursor walks as any list's.
func tallTable(t *testing.T, width, height, n int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	table := view.Table{Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}}, Total: n}
	for i := 1; i <= n; i++ {
		table.Rows = append(table.Rows, []string{strconv.Itoa(i), fmt.Sprintf("task %d", i)})
	}
	sized, _ := New(testRegistry(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	shown, _ := sized.(Model).Update(resultMsg{
		cap:  plugin.Capability{ID: "demo.tall", Summary: "a tall table", Safety: plugin.Read},
		view: table,
	})
	return shown.(Model)
}

// paneLines is what the pane shows, line for line, without the panel's border.
func paneLines(m Model) []string {
	drawn := strings.Split(plain(m.resultView()), "\n")
	var out []string
	for _, line := range drawn[1:] {
		if strings.HasPrefix(line, "╰") {
			break
		}
		out = append(out, line)
	}
	return out
}

var taskOnLine = regexp.MustCompile(`task (\d+)\b`)

// tasksShown is the rows of a tall table the pane shows.
func tasksShown(m Model) map[int]bool {
	shown := map[int]bool{}
	for _, line := range paneLines(m) {
		if found := taskOnLine.FindStringSubmatch(line); found != nil {
			n, _ := strconv.Atoi(found[1])
			shown[n] = true
		}
	}
	return shown
}

// headed says the pane opens on the table's heading, which is one line: the
// column names over the rows.
func headed(lines []string) bool {
	return len(lines) > 1 && strings.Contains(lines[0], "ID") && strings.Contains(lines[0], "TASK")
}

func TestATallTableKeepsItsHeadingsOnThePaneWhileItsRowsScroll(t *testing.T) {
	m := tallTable(t, 100, 20, 200)
	paged := send(t, m, "pgdown")
	if lines := paneLines(paged); !headed(lines) {
		t.Fatalf("a page down the pane opens on:\n%s", strings.Join(lines, "\n"))
	}
	for _, key := range []string{"down", "ctrl+d", "end"} {
		if lines := paneLines(send(t, paged, key)); !headed(lines) {
			t.Errorf("after %s the headings are gone:\n%s", key, strings.Join(lines, "\n"))
		}
	}
	if lines := paneLines(m); !strings.Contains(lines[0], "200 rows") || !headed(lines[2:]) {
		t.Errorf("at the top the pane is not the answer as drawn:\n%s", strings.Join(lines, "\n"))
	}
}

// The headings cover the lines the rows scroll under, so a page is the room
// under them: turned a page at a time, down and back up, every row is on the
// pane at some point.
func TestPagingUnderTheHeadingsSkipsNoRow(t *testing.T) {
	const n = 200
	for _, size := range [][2]int{{100, 20}, {80, 24}, {60, 13}} {
		m := tallTable(t, size[0], size[1], n)
		for _, keys := range [][2]string{{"pgdown", "pgup"}, {"ctrl+d", "ctrl+u"}} {
			down, up := map[int]bool{}, map[int]bool{}
			at := m
			for range 200 {
				for r := range tasksShown(at) {
					down[r] = true
				}
				if at.viewport.AtBottom() {
					break
				}
				at = send(t, at, keys[0])
			}
			for range 200 {
				for r := range tasksShown(at) {
					up[r] = true
				}
				if at.viewport.AtTop() {
					break
				}
				at = send(t, at, keys[1])
			}
			for r := 1; r <= n; r++ {
				if !down[r] || !up[r] {
					t.Errorf("%dx%d by %s: row %d was never on the pane (down %v, up %v)", size[0], size[1], keys[0], r, down[r], up[r])
					break
				}
			}
		}
	}
}

// A list walked by its cursor keeps its headings too, and the cursor's row is
// never one of the lines under them.
func TestAWalkedListKeepsItsHeadingsAndItsCursorInSight(t *testing.T) {
	m := longList(t, 100, 20, 80)
	for step := range 60 {
		m = send(t, m, "down")
		lines := paneLines(m)
		if step > 20 && !headed(lines) {
			t.Fatalf("step %d: the headings are gone:\n%s", step, strings.Join(lines, "\n"))
		}
		if !tasksShown(m)[m.row+1] {
			t.Fatalf("step %d: the cursor's row, task %d, is not on the pane:\n%s", step, m.row+1, strings.Join(lines, "\n"))
		}
	}
	paged := send(t, m, "pgdown")
	if lines := paneLines(paged); !headed(lines) || !tasksShown(paged)[paged.row+1] {
		t.Errorf("a page down the list lost its headings or its cursor (task %d):\n%s", paged.row+1, strings.Join(lines, "\n"))
	}
}

// A pane of one line has no room for a heading and a row, and the row is what it
// shows: the heading alone left the next key acting on a row nobody could see.
func TestAPaneOfOneLineShowsTheCursorsRowAndNoHeading(t *testing.T) {
	m := longList(t, 100, 4, 30)
	if h := m.viewport.Height(); h != 1 {
		t.Fatalf("the pane has %d lines, want one", h)
	}
	for step := range 5 {
		m = send(t, m, "down")
		if !tasksShown(m)[m.row+1] {
			t.Fatalf("step %d: the cursor's row, task %d, is not on the pane:\n%s", step, m.row+1, strings.Join(paneLines(m), "\n"))
		}
	}
	for h := 4; h <= 7; h++ {
		var ran []string
		m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(30) }, 100, h)
		for range 5 {
			m = send(t, m, "down")
		}
		_, cmd := m.Update(pressFor("p"))
		drain(t, cmd)
		if want := []string{"promote " + relayID(5)}; !slices.Equal(ran, want) {
			t.Errorf("in a window of %d lines p ran %v on the row highlighted, want %v", h, ran, want)
		}
	}
}

// records is a model on a list of n records of fields fields each, every one of
// them asked for, at a width too narrow for its grid.
func records(t *testing.T, width, height, n, fields int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	cols := []view.Column{{Name: "name"}}
	for f := range fields {
		cols = append(cols, view.Column{Name: fmt.Sprintf("field%d", f)})
	}
	rows := make([][]string, n)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("row-%02d", i)}
		for f := range fields {
			rows[i] = append(rows[i], fmt.Sprintf("value %d of row %02d, long enough", f, i))
		}
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "demo.list", Summary: "list", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{{Key: "x", Label: "remove", Target: "demo.rm", Source: plugin.ActionRow}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Table{Columns: cols, Rows: rows}, nil
				}},
			{ID: "demo.rm", Summary: "remove", Safety: plugin.Write, Idempotent: true,
				Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "n"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "removed"}, nil
				}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Capability("demo.list")
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: view.Table{Columns: cols, Rows: rows}})
	m := asRecords(t, shown.(Model), "")
	if strings.Contains(m.viewport.GetContent(), "FIELD0") {
		t.Fatalf("the list is a grid at this width:\n%s", m.viewport.GetContent())
	}
	return m
}

// Walked down, the pane brings the whole of the selected record into view, its
// name first: it stopped as soon as the name was on the last line, and the
// screen showed the record above with the selected one's fields under the fold.
func TestWalkingDownRecordsShowsTheSelectedRecordFromItsName(t *testing.T) {
	m := records(t, 44, 24, 12, 3)
	for step := range 11 {
		m = send(t, m, "down")
		pane := strings.Join(paneLines(m), "\n")
		name := fmt.Sprintf("▸ row-%02d", m.row)
		last := fmt.Sprintf("value 2 of row %02d", m.row)
		if !strings.Contains(pane, name) || !strings.Contains(pane, last) {
			t.Fatalf("step %d: the pane does not show the whole of row-%02d:\n%s", step+1, m.row, pane)
		}
	}
}

// A record taller than the pane opens on its name, and turned under it keeps
// the name at the top: its fields are not anonymous.
func TestARecordTallerThanThePaneKeepsItsNameInSight(t *testing.T) {
	m := records(t, 44, 16, 4, 16)
	m = send(t, m, "end")
	name := fmt.Sprintf("▸ row-%02d", m.row)
	lines := paneLines(m)
	if !strings.Contains(lines[0], name) {
		t.Fatalf("end does not open the last record on its name:\n%s", strings.Join(lines, "\n"))
	}
	turned := send(t, m, "pgdown")
	lines = paneLines(turned)
	if turned.viewport.YOffset() == m.viewport.YOffset() {
		t.Fatalf("the pane did not turn under the last record")
	}
	if !strings.Contains(lines[0], name) {
		t.Errorf("turned under the last record, the pane lost its name:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(strings.Join(lines, "\n"), "value 15 of row 03") {
		t.Errorf("turned under the last record, the pane does not reach its last field:\n%s", strings.Join(lines, "\n"))
	}
}
