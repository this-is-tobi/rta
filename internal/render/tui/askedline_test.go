package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lineColumns are the columns of rowBoard's list after its unit, each an input of what R
// runs.
var lineColumns = []string{"namespace", "node", "zone", "rack", "owner", "team"}

// rowBoard is a TUI of width by height on a list of one row, cells by column, with prod
// on: R restarts the unit of the row, asking first. ran is the calls that were made, each
// with every input it went out with.
func rowBoard(t *testing.T, ran *[]string, width, height int, cells map[string]string, values map[string]any) Model {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	inputs := []plugin.Field{{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}, host}
	columns := []view.Column{{Name: "Unit", Kind: view.KindName}}
	row := []view.Cell{view.Name(cells["unit"])}
	for _, name := range lineColumns {
		inputs = append(inputs, plugin.Field{Name: name, Type: plugin.String, Help: name})
		columns = append(columns, view.Column{Name: name, Priority: 3})
		row = append(row, view.Plain(cells[name]))
	}
	restart := func(_ context.Context, req plugin.Request) (view.View, error) {
		said := []string{"unit=" + req.String("unit"), "host=" + req.String("host")}
		for _, name := range lineColumns {
			said = append(said, name+"="+req.String(name))
		}
		*ran = append(*ran, strings.Join(said, " "))
		return view.Text{Body: "done"}, nil
	}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{host},
			Actions: []plugin.Action{{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionRow, Confirm: true}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				tb := view.Table{Columns: columns}
				tb.Add(row...)
				return tb, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true, Inputs: inputs, Run: restart},
	}}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.unit.list"}}}, p)
	switchTo(t, "prod")
	m = tickedOver(t, sent(t, m, tea.WindowSizeMsg{Width: width, Height: height}))
	list, _ := m.reg.Capability("site.unit.list")
	m.current, m.lastValues = list, values
	m = delivered(t, m, m.startRun(list, values, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want the list", m.mode, m.result.err)
	}
	return m
}

// screenSays is the screen as it is drawn, every row of it, with its runs of spaces made one.
func screenSays(m Model) string {
	rows := strings.Split(plain(m.View().Content), "\n")
	for i, row := range rows {
		rows[i] = strings.Join(strings.Fields(row), " ")
	}
	return strings.Join(rows, "\n")
}

// The record is whoever named it's to write, so a name cannot read as more of the line: it
// is shown as a record is, quoted where it holds a space, and one too long for the line
// loses its middle. The environment is never cut, nor put on a row the screen does not
// draw, whatever the name is.
func TestTheRecordCannotSpeakForTheLine(t *testing.T) {
	forged := "web-1 on staging (namespace shop)"
	for what, name := range map[string]string{
		"a name that reads as the line": forged,
		"a run of spaces in it":         "web-1 on" + strings.Repeat(" ", 400) + "staging (namespace shop)",
		"a long name":                   "web-1-" + strings.Repeat("a", 900) + "-end",
	} {
		for _, size := range [][2]int{{36, 12}, {60, 16}, {80, 24}} {
			t.Run(fmt.Sprintf("%s at %d", what, size[0]), func(t *testing.T) {
				var ran []string
				m := pressing(t, rowBoard(t, &ran, size[0], size[1], map[string]string{"unit": name}, nil), "R")
				drawn := screenSays(m)
				if !strings.Contains(drawn, " on prod") {
					t.Errorf("the screen does not say where:\n%s", drawn)
				}
				if strings.Contains(name, " ") && !strings.Contains(footLine(m), `restart "web-1`) {
					t.Errorf("the name reads as the line: %q", footLine(m))
				}
				if strings.Count(plain(m.footerFor(m.mode)), "\n")+1 > size[1]/2+1 {
					t.Errorf("the line takes more rows than half the screen:\n%s", plain(m.footerFor(m.mode)))
				}
				if len(name) > size[0] && !strings.Contains(footLine(m), "…") {
					t.Errorf("a name longer than the screen is not shortened: %q", footLine(m))
				}
				if !strings.Contains(footLine(m), "web-1") || !strings.Contains(footLine(m), name[len(name)-3:]) {
					t.Errorf("the name has lost one of its ends: %q", footLine(m))
				}
				if pressing(t, m, "enter"); len(ran) != 1 || !strings.HasPrefix(ran[0], "unit="+name+" host=prod.internal") {
					t.Errorf("enter ran %q", ran)
				}
			})
		}
	}
}
