package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A write whose answer carries a warning opens that answer as a page, where a
// clean one is a line in the footer: the line is the answer's first sentence,
// and a warning beside it — a name the write reached that another is drawn
// as, a part it could not do — was dropped with the rest. esc goes back to the
// page the write was launched from, reloaded, as the footer line would have.
func TestAWarnedWriteOpensItsAnswerAsAPage(t *testing.T) {
	var doneLog []int
	reg := listRegistry(t, &doneLog)
	m := detailPage(t, reg, listResult(t, reg))

	acted, _ := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	done, _ := reg.Capability("note.done")
	warned := view.Text{Body: "done: 1", Warnings: []view.Error{
		{Code: "note.look.alike", Message: "another note is drawn the same", Advisory: true},
	}}
	opened, _ := acted.(Model).Update(resultMsg{cap: done, view: warned})
	om := opened.(Model)
	if om.mode != modeResult || om.current.ID != "note.done" {
		t.Fatalf("after a warned done: mode=%v current=%s, want its answer on a page", om.mode, om.current.ID)
	}
	if om.flash != "" {
		t.Errorf("the answer was flashed as well: %q", om.flash)
	}
	if pane := plain(om.viewport.View()); !strings.Contains(pane, "note.look.alike") {
		t.Errorf("the page does not say the warning:\n%s", pane)
	}
	back, _ := om.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if bm := back.(Model); bm.mode != modeRunning || bm.current.ID != "note.show" {
		t.Fatalf("esc: mode=%v current=%s, want the page it was launched from, reloaded", bm.mode, bm.current.ID)
	}
}

// A warned write that removed the record its launching page was about opens
// its answer all the same, and that page leaves the trail first: esc goes back
// to the list, as the footer line would have, and not to a page of a record
// that is no longer there.
func TestAWarnedRemovalOpensItsAnswerAndLeavesThePageItRemoved(t *testing.T) {
	var doneLog []int
	reg := listRegistry(t, &doneLog)
	m := detailPage(t, reg, listResult(t, reg))

	removed, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	rm := removed.(Model)
	rmCap, _ := reg.Capability("note.rm")
	shown, _ := rm.Update(previewMsg{cap: rmCap, view: view.Text{Body: "would remove 1"}, seq: rm.runSeq})
	consented, _ := shown.(Model).Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	cm := consented.(Model)
	warned := view.Text{Body: "removed", Warnings: []view.Error{{Code: "note.rm.partial", Message: "its attachment was left"}}}
	opened, _ := cm.Update(resultMsg{cap: rmCap, view: warned, seq: cm.runSeq})
	om := opened.(Model)
	if om.mode != modeResult || om.current.ID != "note.rm" {
		t.Fatalf("after a warned remove: mode=%v current=%s, want its answer on a page", om.mode, om.current.ID)
	}
	if om.subjectGone || om.refreshPending {
		t.Errorf("the write's state outlived its answer: subjectGone=%v refreshPending=%v", om.subjectGone, om.refreshPending)
	}
	if len(om.trail) != 1 || om.trail[0].cap.ID != "note.list" {
		t.Fatalf("trail = %v, want just the list", om.trail)
	}
	back, _ := om.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if bm := back.(Model); bm.mode != modeRunning || bm.current.ID != "note.list" {
		t.Fatalf("esc: mode=%v current=%s, want the list", bm.mode, bm.current.ID)
	}
}
