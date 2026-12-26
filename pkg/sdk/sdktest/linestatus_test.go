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
