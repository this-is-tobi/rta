package wire

import (
	"testing"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The word a line declares crosses both ways, and one that is no status word is
// dropped on the way in and its line kept, graded by its text.
func TestALinesStatusCrossesWhereItIsAWord(t *testing.T) {
	sent := view.KeyValue{Pairs: []view.Pair{{Key: "replicas", Value: "0 of 3 ready", Status: "fail"}}}
	back, ok := ViewFromProto(ViewToProto(sent)).(view.KeyValue)
	if !ok || len(back.Pairs) != 1 || back.Pairs[0] != sent.Pairs[0] {
		t.Fatalf("the line came back as %+v, want %+v", back.Pairs, sent.Pairs)
	}
	odd := &rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
		Pairs: []*rtav1.Pair{{Key: "odd", Value: "ok", Status: "Not A Word"}},
	}}}
	kv, ok := ViewFromProto(odd).(view.KeyValue)
	if !ok {
		t.Fatalf("a key/value page came back as %T", ViewFromProto(odd))
	}
	if kv.Pairs[0].Status != "" || kv.Pairs[0].Value != "ok" {
		t.Errorf("a malformed status crossed, or took its line: %+v", kv.Pairs[0])
	}
}
