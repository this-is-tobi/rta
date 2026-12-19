package wire

import (
	"testing"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A figure names a number, so it is held to a number's name on the way in
// from a plugin: one outside the grammar is dropped and its line kept.
func TestAFigureThatIsNotANameIsDroppedOnTheWayIn(t *testing.T) {
	wire := &rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
		Pairs: []*rtav1.Pair{
			{Key: "mem", Value: "79%", Figure: "mem_percent"},
			{Key: "odd", Value: "1", Figure: "Not A Name"},
		},
		Numbers: map[string]float64{"mem_percent": 79},
	}}}
	kv, ok := ViewFromProto(wire).(view.KeyValue)
	if !ok {
		t.Fatalf("a key/value page came back as %T", ViewFromProto(wire))
	}
	if kv.Pairs[0].Figure != "mem_percent" {
		t.Errorf("a well-formed figure did not cross: %+v", kv.Pairs[0])
	}
	if kv.Pairs[1].Figure != "" || kv.Pairs[1].Value != "1" {
		t.Errorf("a malformed figure crossed, or took its line: %+v", kv.Pairs[1])
	}
}
