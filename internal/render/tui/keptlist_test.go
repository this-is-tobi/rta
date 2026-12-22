package tui

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unranked is relayDeploys as a plugin that says nothing of its columns answers
// it: none is one a narrow pane may give up.
func unranked(n int) view.Table {
	t := relayDeploys(n)
	for i := range t.Columns {
		t.Columns[i].Priority, t.Columns[i].Role = 0, view.RoleNone
	}
	t.Columns[1].Role = view.RoleTitle
	return t
}

// A list on a narrow terminal stays a list: a line a row, whatever its plugin
// said of its columns, with the ones left out named and the key that shows a row
// whole. It was a card of a dozen lines a row, and a pane held one deploy.
func TestAListOnANarrowTerminalIsALineARow(t *testing.T) {
	var ran []string
	for _, w := range []int{60, 80, 100} {
		m := relayOn(t, "relay.events", &ran, func() view.View { return unranked(8) }, w, 40)
		plan, _, ok := cli.PlanFor(m.result.raw, "", m.resultOptions())
		if !ok || plan.Layout != cli.LayoutGrid {
			t.Fatalf("at %d the list is drawn as records:\n%s", w, plain(m.viewport.GetContent()))
		}
		marks := m.result.drawn.marksFor(m.result.raw, m.resultOptions())
		for _, mark := range marks {
			if mark.Lines != 1 {
				t.Errorf("at %d row %d takes %d lines", w, mark.Row, mark.Lines)
			}
		}
		if len(marks) != 9 {
			t.Errorf("at %d the list draws %d of its heading and eight rows", w, len(marks))
		}
		said := strings.Join(strings.Fields(plain(m.viewport.GetContent())), " ")
		for _, want := range []string{"SERVICE", "STATUS", "hidden to fit: ", "Pipeline", "space shows the row whole"} {
			if !strings.Contains(said, want) {
				t.Errorf("at %d the list does not say %q:\n%s", w, want, plain(m.viewport.GetContent()))
			}
		}
	}
}

// asRecords is m with every column of its list under section asked for: what a
// pane too narrow for them all draws as records, a block of lines a row.
func asRecords(t *testing.T, m Model, section string) Model {
	t.Helper()
	p, ok := tableAt(m.result.raw, section)
	if !ok {
		t.Fatalf("no table under %q", section)
	}
	var names []string
	for _, c := range p.table.Columns {
		names = append(names, c.Name)
	}
	asked := m.result.lens
	asked.on = heldWith(asked.on, section, names)
	m.result = m.result.inLens(asked)
	m.renderResult()
	return m
}

// The list beside a record stays one too, in the two fifths less it has, and the
// record has the fields it gave up.
func TestAListBesideARecordIsALineARow(t *testing.T) {
	var ran []string
	m := relayOn(t, "relay.events", &ran, func() view.View { return unranked(8) }, 120, 60)
	m = keysOn(t, m, "down", "space")
	recordOnScreen(t, m, inspectSplit, false)
	if plan, _, _ := cli.PlanFor(m.result.raw, "", m.resultOptions()); plan.Layout != cli.LayoutGrid {
		t.Errorf("beside a record the list is drawn as records:\n%s", plain(m.viewport.GetContent()))
	}
	if marked := markBefore(t, m, "pipeline"); marked != "+" {
		t.Errorf("the pipeline, which the list gave up, is marked %q in the record", marked)
	}
}

// What a call would do is read before it is confirmed, on a screen with no row
// to open: every field of it is on that screen, whatever the width.
func TestThePreviewOfACallKeepsEveryField(t *testing.T) {
	m := deploysOn(t, 4, 80, 60)
	c, _ := m.reg.Capability("relay.rollback")
	m.showConfirm(resultMsg{cap: c, view: unranked(3)})
	shown := plain(m.viewport.GetContent())
	for _, field := range []string{"pipeline", "config", "rollout", "message", "commit"} {
		if strings.Count(shown, "  "+field+" ") != 3 && strings.Count(shown, "  "+field+"\n") != 3 {
			t.Errorf("the preview does not say the %s of each of three deploys:\n%s", field, shown)
		}
	}
	if strings.Contains(shown, "hidden to fit: ID") || strings.Contains(shown, "space shows") {
		t.Errorf("the preview left columns out:\n%s", shown)
	}
}
