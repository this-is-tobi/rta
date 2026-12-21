package wire

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A capability's title crosses the wire both ways, and a declaration written
// before the field existed has none, so its tile is headed by the ID alone.
func TestACapabilitysTitleCrossesTheWireAndAbsentMeansNone(t *testing.T) {
	in := plugin.Capability{ID: "demo.thing.list", Summary: "list things", Title: "Things", Safety: plugin.Read}
	sent := CapabilityToProto(in)
	if sent.GetTitle() != "Things" {
		t.Errorf("encoded title %q, want Things", sent.GetTitle())
	}
	out, unknown := CapabilityFromProto(sent)
	if len(unknown) != 0 || out.Title != "Things" {
		t.Errorf("decoded title %q (unknown %v), want Things", out.Title, unknown)
	}

	old := &rtav1.Capability{Id: "demo.thing.list", Safety: rtav1.Safety_SAFETY_READ}
	if got, _ := CapabilityFromProto(old); got.Title != "" {
		t.Errorf("a declaration without the field decoded to title %q", got.Title)
	}
}
