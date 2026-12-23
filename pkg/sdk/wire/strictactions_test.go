package wire

import (
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// treed is a tree whose nodes open a page, one key of each kind an rta may and may
// not read in part.
func treed() plugin.Capability {
	return plugin.Capability{ID: "demo.file.tree", Summary: "files", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "root", Type: plugin.Path, Help: "the folder", Default: "."}},
		Actions: []plugin.Action{
			{Key: "enter", Label: "open", Target: "demo.file.show", Source: plugin.ActionNode, Bare: true},
			{Key: "o", Label: "open", Target: "demo.file.show", Source: plugin.ActionRow, Under: "root"},
			{Key: "x", Label: "remove", Target: "demo.file.rm", Source: plugin.ActionRow},
			{Key: "a", Label: "add", Target: "demo.file.add"},
		}}
}

// A host drops a field it was built without, and an action read in part is another
// action: enter on a source it does not know is refused with the whole plugin, and a
// row's path without the folder it is beneath opens the file of that name in the
// folder rta runs in. So neither is where such a host looks.
func TestAnOlderHostIsNotSentAnActionItWouldReadInPart(t *testing.T) {
	sent := CapabilityToProto(treed())
	for _, a := range sent.GetActions() {
		if a.GetUnder() != "" || a.GetSource() == rtav1.ActionSource_ACTION_SOURCE_NODE {
			t.Errorf("%s %s is sent where a host that cannot read it whole reads it", a.GetKey(), a.GetLabel())
		}
	}
	// What that host reads: the message less the field it has no name for.
	sent.StrictActions = nil
	got, unknown := CapabilityFromProto(crossed(t, sent))
	if len(unknown) != 0 || !reflect.DeepEqual(got.Actions, treed().Actions[2:]) {
		t.Errorf("it offers %+v and reports %v", got.Actions, unknown)
	}
}

// The next thing an action may say goes where this host will do the same: an action
// it cannot read whole is a key it does not offer, and every other one stays.
func TestAnActionThisHostCannotReadWholeIsNotOffered(t *testing.T) {
	for name, later := range map[string]func(*rtav1.Action){
		"a source added since": func(a *rtav1.Action) { a.Source = 99 },
		"a field added since": func(a *rtav1.Action) {
			raw := protowire.AppendTag(nil, 98, protowire.BytesType)
			a.ProtoReflect().SetUnknown(protowire.AppendString(raw, "said later"))
		},
	} {
		sent := CapabilityToProto(treed())
		later(sent.StrictActions[0])
		got, unknown := CapabilityFromProto(crossed(t, sent))
		if len(unknown) != 0 || !reflect.DeepEqual(got.Actions, treed().Actions[1:]) {
			t.Errorf("%s: it offers %+v and reports %v", name, got.Actions, unknown)
		}
	}
	if got, _ := CapabilityFromProto(crossed(t, CapabilityToProto(treed()))); !reflect.DeepEqual(got.Actions, treed().Actions) {
		t.Errorf("read whole, it offers %+v", got.Actions)
	}
}

// A file's name need not be UTF-8, and one that is not would fail the whole answer
// where only its node cannot be opened. A plugin that is not built on this SDK is
// held to the same on the way in.
func TestANodeIsCalledOnlyWhatAValueMayBe(t *testing.T) {
	for name, ref := range map[string]string{"not UTF-8": "caf\xe9", "too long": strings.Repeat("a", 5000)} {
		sent := ViewToProto(view.Tree{Roots: []view.Node{{Label: "drawn", Ref: ref}}})
		wire, err := proto.Marshal(sent)
		if err != nil {
			t.Fatalf("%s: a node that cannot be opened cost the answer: %v", name, err)
		}
		var read rtav1.View
		if err := proto.Unmarshal(wire, &read); err != nil {
			t.Fatal(err)
		}
		if n := ViewFromProto(&read).(view.Tree).Roots[0]; n.Ref != "" || n.Label != "drawn" {
			t.Errorf("%s: the node came back as %+v", name, n)
		}
	}
	long := &rtav1.View{Kind: &rtav1.View_Tree{Tree: &rtav1.Tree{Roots: []*rtav1.Node{{Label: "drawn", Ref: strings.Repeat("a", 5000)}}}}}
	if n := ViewFromProto(long).(view.Tree).Roots[0]; n.Ref != "" {
		t.Errorf("a name past the longest one a value may be was read, %d bytes of it", len(n.Ref))
	}
}
