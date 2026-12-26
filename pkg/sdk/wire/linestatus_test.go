package wire

import (
	"testing"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The grade a line or a cell declares crosses both ways. A word that is no grade is what
// a plugin declared before there was a closed set of them, and is read as the host reads
// that word in a text: plain where it knows it for none, since the producer said that the
// text is not what grades it.
func TestAGradeCrossesAndAnOlderWordIsReadAsOne(t *testing.T) {
	for word, want := range map[string]view.Grade{
		"": "", "fail": view.GradeFail, "running": view.GradeRunning, "plain": view.GradePlain,
		"sealed": view.GradeFail, "notready schedulingdisabled": view.GradeFail, "off": view.GradeInfo,
		"touched": view.GradePlain, "Not A Word": view.GradePlain,
	} {
		page := &rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
			Pairs: []*rtav1.Pair{{Key: "replicas", Value: "ok", Status: word}},
		}}}
		kv, ok := ViewFromProto(page).(view.KeyValue)
		if !ok || len(kv.Pairs) != 1 {
			t.Fatalf("a key/value page came back as %+v", ViewFromProto(page))
		}
		if kv.Pairs[0].Status != want || kv.Pairs[0].Value != "ok" {
			t.Errorf("a line graded %q came in as %+v, want %q", word, kv.Pairs[0], want)
		}
		list := &rtav1.View{Kind: &rtav1.View_Table{Table: &rtav1.Table{
			Columns: []*rtav1.Column{{Name: "State", Kind: rtav1.ColumnKind_COLUMN_KIND_STATUS}},
			Rows:    []*rtav1.Row{{Cells: []string{"ok"}, Values: []string{word}}},
		}}}
		tbl, ok := ViewFromProto(list).(view.Table)
		if !ok || len(tbl.Rows) != 1 {
			t.Fatalf("a table came back as %+v", ViewFromProto(list))
		}
		if got := tbl.Declared(0, 0); got != want {
			t.Errorf("a cell graded %q came in as %q, want %q", word, got, want)
		}
	}

	sent := view.Table{Columns: []view.Column{{Name: "State", Kind: view.KindStatus}}}
	sent.Add(view.Status("2 of 3 ready", view.GradeWarn))
	back, ok := ViewFromProto(ViewToProto(sent)).(view.Table)
	if !ok || back.Declared(0, 0) != view.GradeWarn || back.Rows[0][0] != "2 of 3 ready" {
		t.Errorf("the cell came back as %+v", back)
	}
}
