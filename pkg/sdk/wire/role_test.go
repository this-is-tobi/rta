package wire

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A column's role crosses the wire both ways, beside its priority and kind,
// and an absent one is none: a table written before the field existed names
// its row by its first column.
func TestAColumnsRoleCrossesTheWireAndAbsentMeansNone(t *testing.T) {
	in := view.Table{Columns: []view.Column{
		{Name: "id", Kind: view.KindNumber, Role: view.RoleID, Priority: 2},
		{Name: "note", Role: view.RoleTitle},
		{Name: "tags"},
	}}
	out, ok := ViewFromProto(ViewToProto(in)).(view.Table)
	if !ok {
		t.Fatalf("round trip made %#v", ViewFromProto(ViewToProto(in)))
	}
	want := []view.Column{
		{Name: "id", Kind: view.KindNumber, Role: view.RoleID, Priority: 2},
		{Name: "note", Role: view.RoleTitle},
		{Name: "tags"},
	}
	for i, c := range out.Columns {
		if c != want[i] {
			t.Errorf("column %d crossed as %#v, want %#v", i, c, want[i])
		}
	}
	if got := out.TitleColumn(); got != 1 {
		t.Errorf("TitleColumn after the wire = %d, want 1", got)
	}

	old := &rtav1.Column{Name: "x"}
	got := ViewFromProto(&rtav1.View{Kind: &rtav1.View_Table{Table: &rtav1.Table{Columns: []*rtav1.Column{old}}}}).(view.Table)
	if got.Columns[0].Role != view.RoleNone {
		t.Errorf("a column without the field decoded to role %q", got.Columns[0].Role)
	}
}

// A column that asks to be read whole crosses the wire asking it, beside its
// role and priority, and a column written before the field existed may be cut
// as it always could.
func TestAColumnsAskToBeReadWholeCrossesTheWire(t *testing.T) {
	in := view.Table{Columns: []view.Column{
		{Name: "for"},
		{Name: "value", Whole: true, Role: view.RoleTitle},
		{Name: "command", Whole: true, Priority: 1},
	}}
	out, ok := ViewFromProto(ViewToProto(in)).(view.Table)
	if !ok {
		t.Fatalf("round trip made %#v", ViewFromProto(ViewToProto(in)))
	}
	for i, c := range out.Columns {
		if c != in.Columns[i] {
			t.Errorf("column %d crossed as %#v, want %#v", i, c, in.Columns[i])
		}
	}

	old := &rtav1.Column{Name: "x"}
	got := ViewFromProto(&rtav1.View{Kind: &rtav1.View_Table{Table: &rtav1.Table{Columns: []*rtav1.Column{old}}}}).(view.Table)
	if got.Columns[0].Whole {
		t.Error("a column without the field decoded as one to read whole")
	}
}

// A role this build does not know is a plain column, not an error: a plugin
// newer than the host names a role the host cannot draw, and the column still
// has to show.
func TestARoleThisBuildDoesNotKnowDecodesToNone(t *testing.T) {
	unknown := &rtav1.Column{Name: "x", Role: rtav1.ColumnRole(99)}
	got := ViewFromProto(&rtav1.View{Kind: &rtav1.View_Table{Table: &rtav1.Table{Columns: []*rtav1.Column{unknown}}}}).(view.Table)
	if got.Columns[0].Role != view.RoleNone {
		t.Errorf("an unknown role decoded to %q", got.Columns[0].Role)
	}
}

// A role outside the contract's set cannot be named on the wire, so it is sent
// as none rather than as whatever the zero value happens to be.
func TestARoleOutsideTheSetIsSentAsNone(t *testing.T) {
	in := view.Table{Columns: []view.Column{{Name: "a", Role: view.ColumnRole("headline")}}}
	got := ViewFromProto(ViewToProto(in)).(view.Table)
	if got.Columns[0].Role != view.RoleNone {
		t.Errorf("a role outside the set crossed as %q", got.Columns[0].Role)
	}
}
