package wire

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// carrying puts a field under the number given on m, as a build that has one
// there sends it.
func carrying(m proto.Message, number protowire.Number) {
	raw := protowire.AppendTag(nil, number, protowire.VarintType)
	m.ProtoReflect().SetUnknown(protowire.AppendVarint(raw, 1))
}

// What this rta has no field for is dropped, which is right for whatever is safe
// to ignore and is still not nothing: it is found wherever in a declaration it
// stands, so that one line can say so.
func TestADeclarationHoldingWhatThisHostDoesNotReadSaysSo(t *testing.T) {
	declaration := func() *rtav1.Plugin {
		full := fullDeclaration()
		full.Runs = []plugin.Program{{Name: "demotool"}}
		p := PluginToProto(full)
		c := p.Capabilities[0]
		c.Examples = []*rtav1.Example{{Title: "one", Values: map[string]*rtav1.Value{"key": {}}}}
		return p
	}
	if Unread(crossed(t, declaration())) {
		t.Error("a declaration this rta reads whole is said to hold something it does not read")
	}
	const later = 98
	for where, change := range map[string]func(*rtav1.Plugin){
		"the plugin":              func(p *rtav1.Plugin) { carrying(p, later) },
		"a program":               func(p *rtav1.Plugin) { carrying(p.Runs[0], later) },
		"a capability":            func(p *rtav1.Plugin) { carrying(p.Capabilities[0], later) },
		"an input":                func(p *rtav1.Plugin) { carrying(p.Capabilities[0].Inputs[0], later) },
		"the value of an example": func(p *rtav1.Plugin) { carrying(p.Capabilities[0].Examples[0].Values["key"], later) },
		"a role of an input":      func(p *rtav1.Plugin) { p.Capabilities[0].Inputs[0].Endpoint = later },
	} {
		p := declaration()
		change(p)
		if !Unread(crossed(t, p)) {
			t.Errorf("%s holds something this rta does not read, and nothing says so", where)
		}
	}
}

// A number the contract has retired is an older plugin's and not a newer one's:
// no rta to come reads it, so nobody is sent to look for one.
func TestAFieldTheContractRetiredIsNotANewerOne(t *testing.T) {
	const retired = 16
	p := PluginToProto(fullDeclaration())
	field := p.Capabilities[0].Inputs[0]
	if !field.ProtoReflect().Descriptor().ReservedRanges().Has(retired) {
		t.Fatalf("%d is no longer a retired number of an input; take one that is", retired)
	}
	carrying(field, retired)
	if Unread(crossed(t, p)) {
		t.Error("a retired field reads as one this rta is too old for")
	}
}
