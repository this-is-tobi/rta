package wire

import (
	"reflect"
	"slices"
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
			{Key: "u", Label: "unlock", Target: "demo.file.unlock", Source: plugin.ActionRow, Confirm: true},
			{Key: "d", Label: "done", Target: "demo.file.done", Source: plugin.ActionRow},
		}}
}

// parted is a key that takes half of its record from the page and half from the row.
func parted() plugin.Action {
	return plugin.Action{Key: "p", Label: "part", Target: "demo.file.part", Source: plugin.ActionRow,
		Seed: map[string]string{"root": plugin.FromPage, "part": "Part"}}
}

// A host drops a field it was built without, and an action read in part is another
// action: enter on a source it does not know is refused with the whole plugin, and a
// row's path without the folder it is beneath opens the file of that name in the
// folder rta runs in, one that asks first would run on one press, and one that takes part
// of its record from the page would look for it in a column. So none of them is where such
// a host looks.
func TestAnOlderHostIsNotSentAnActionItWouldReadInPart(t *testing.T) {
	declared := treed()
	declared.Actions = append(declared.Actions, parted())
	sent := CapabilityToProto(declared)
	for _, a := range sent.GetActions() {
		if a.GetUnder() != "" || a.GetConfirm() || len(a.GetFromPage()) > 0 || a.GetSource() == rtav1.ActionSource_ACTION_SOURCE_NODE {
			t.Errorf("%s %s is sent where a host that cannot read it whole reads it", a.GetKey(), a.GetLabel())
		}
	}
	// What that host reads: the message less the field it has no name for.
	sent.StrictActions, sent.StrictPlaces = nil, nil
	got, unknown := CapabilityFromProto(crossed(t, sent))
	if want := slices.Delete(treed().Actions[2:], 2, 3); len(unknown) != 0 || !reflect.DeepEqual(got.Actions, want) {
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

// The order an author wrote is the order a footer offers the keys in, and the two lists
// they cross in have none between them. A plugin built before that was said has the keys
// that must be read whole first, as it always had, and so has one that says it wrongly.
func TestKeysAreOfferedInTheOrderTheyWereWritten(t *testing.T) {
	keysOf := func(mutate func(*rtav1.Capability)) string {
		sent := CapabilityToProto(treed())
		mutate(sent)
		got, _ := CapabilityFromProto(crossed(t, sent))
		var keys []string
		for _, a := range got.Actions {
			keys = append(keys, a.Key)
		}
		return strings.Join(keys, " ")
	}
	for name, tc := range map[string]struct {
		mutate func(*rtav1.Capability)
		want   string
	}{
		"as written":           {func(*rtav1.Capability) {}, "enter o x a u d"},
		"no places":            {func(c *rtav1.Capability) { c.StrictPlaces = nil }, "enter o u x a d"},
		"a place too few":      {func(c *rtav1.Capability) { c.StrictPlaces = c.StrictPlaces[1:] }, "enter o u x a d"},
		"places out of range":  {func(c *rtav1.Capability) { c.StrictPlaces = []uint32{90, 0, 1 << 31} }, "x a d enter o u"},
		"one that is not read": {func(c *rtav1.Capability) { c.StrictActions[0].Source = 99 }, "o x a u d"},
	} {
		if got := keysOf(tc.mutate); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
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

// What a key takes from the page crosses in a field of its own and never as the name of a
// column: a host that reads actions whole and does not know the word would look for that
// column, find none and refuse every press of a key it had offered.
func TestWhatAKeyTakesFromThePageIsNotSentAsAColumn(t *testing.T) {
	sent := ActionToProto(parted())
	if got := sent.GetSeed(); !reflect.DeepEqual(got, map[string]string{"part": "Part"}) || !slices.Equal(sent.GetFromPage(), []string{"root"}) {
		t.Errorf("sent with the columns %v and from the page %v", got, sent.GetFromPage())
	}
	only := plugin.Action{Key: "o", Label: "open", Target: "demo.file.show", Source: plugin.ActionNode,
		Seed: map[string]string{"root": plugin.FromPage}}
	for _, a := range []plugin.Action{parted(), only} {
		if got := ActionFromProto(ActionToProto(a)); !reflect.DeepEqual(got, a) {
			t.Errorf("%+v came back as %+v", a, got)
		}
	}
}
