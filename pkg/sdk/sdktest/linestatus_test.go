package sdktest

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A line's status that is no grade is a word the host may not know, which draws the line
// plain without saying so, and the author is told.
func TestALinesStatusThatIsNoGradeIsAFinding(t *testing.T) {
	check := func(status view.Grade) *recorder {
		kv := view.KeyValue{Pairs: []view.Pair{{Key: "replicas", Value: "0 of 3 ready", Status: status}}}
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return kv, nil }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	for _, status := range []view.Grade{"Not A Word", "sealed", "did not answer"} {
		if rec := check(status); !strings.Contains(rec.errText(), strconv.Quote(string(status))) || !strings.Contains(rec.errText(), `"replicas"`) {
			t.Errorf("the status %q, which is no grade, was accepted: %q", status, rec.errText())
		}
	}
	for _, status := range append(view.Grades(), "") {
		if rec := check(status); len(rec.errs) > 0 {
			t.Errorf("the status %q was refused: %s", status, rec.errText())
		}
	}
}

// A status in a word rta has no grade for is drawn plain on every surface, so it is a
// finding once a word: a grade declared for it, a word that is known and a cell with no
// word in it are none, and neither is a column the author waived.
func TestAStatusNobodyGradedIsAFinding(t *testing.T) {
	var masked []string
	check := func(cfg config, cells ...view.Cell) *recorder {
		tbl := view.Table{Columns: []view.Column{{Name: "Member"}, {Name: "State", Kind: view.KindStatus}}, Redacted: masked}
		for _, cell := range cells {
			tbl.Add(view.Plain("m"), cell)
		}
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) {
			return view.Sections{Items: []view.Section{{Title: "members", View: tbl}}}, nil
		}
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkGrades(rec, drive(rec, p, cfg, t.TempDir(), nil), cfg)
		return rec
	}
	rec := check(noConfig(), view.Plain("Overheating"), view.Plain("overheating — 98 °C"), view.Plain("ok"), view.Plain("Drifting"))
	if len(rec.errs) != 2 || !strings.Contains(rec.errText(), `"Overheating"`) || !strings.Contains(rec.errText(), `"Drifting"`) ||
		!strings.Contains(rec.errText(), `"State"`) {
		t.Errorf("two words nobody graded are told as %d findings: %s", len(rec.errs), rec.errText())
	}
	graded := []view.Cell{view.Status("Overheating", view.GradeFail), view.Status("Drifting", view.GradePlain),
		view.Plain("WARN soon"), view.Plain("—"), view.Plain("3/3"), view.Plain(""), view.Plain("node-1.example"), view.Plain("Running")}
	if rec := check(noConfig(), graded...); len(rec.errs) > 0 {
		t.Errorf("a status with a grade, or with no word in it, is a finding: %s", rec.errText())
	}
	waived := noConfig()
	Skip(RuleGrades, ok().ID, "the words are the service's own")(&waived)
	if rec := check(waived, view.Plain("Drifting")); len(rec.errs) > 0 {
		t.Errorf("a waived capability is held to the rule: %s", rec.errText())
	}
	masked = []string{"State"}
	if rec := check(noConfig(), view.Plain("Drifting")); len(rec.errs) > 0 {
		t.Errorf("a finding says what a masked cell holds: %s", rec.errText())
	}
}

// A cell's declared status that is no grade is told as a line's is.
func TestACellsStatusThatIsNoGradeIsAFinding(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "State", Kind: view.KindStatus}}}
	tbl.Add(view.Status("2 of 3", "sealed"))
	rec := &recorder{}
	checkValues(rec, ok(), tbl)
	if !strings.Contains(rec.errText(), `"sealed"`) || !strings.Contains(rec.errText(), "GradeWarn") {
		t.Errorf("a cell graded sealed was accepted: %q", rec.errText())
	}
}
