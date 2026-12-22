package wire

import (
	"maps"
	"slices"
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

// What a refused capability says that this host has no name for is all there is to
// compare two builds of it by, so it is kept as it arrived, and the same declaration
// says the same whatever order it is sent in.
func TestWhatThisHostCannotReadOfACapabilityIsKeptAsItArrived(t *testing.T) {
	const later, other = 98, 99
	saying := func(m proto.Message, number protowire.Number, values ...string) {
		raw := m.ProtoReflect().GetUnknown()
		for _, v := range values {
			raw = protowire.AppendString(protowire.AppendTag(raw, number, protowire.BytesType), v)
		}
		m.ProtoReflect().SetUnknown(raw)
	}
	of := func(change func(*rtav1.Capability)) map[string][]string {
		c := CapabilityToProto(plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Read, Inputs: []plugin.Field{
			{Name: "key", Type: plugin.String}, {Name: "limit", Type: plugin.Int, Min: 1, Max: 9}}})
		change(c)
		return Later(crossed(t, c))
	}
	same := func(a, b map[string][]string) bool { return maps.EqualFunc(a, b, slices.Equal) }

	if got := of(func(*rtav1.Capability) {}); len(got) != 0 {
		t.Errorf("of a capability this host reads whole it keeps %q", got)
	}
	was := of(func(c *rtav1.Capability) { saying(c, later, "a", "b"); saying(c, other, "x") })
	if got := of(func(c *rtav1.Capability) { saying(c, other, "x"); saying(c, later, "b", "a") }); !same(got, was) {
		t.Errorf("the same declaration in another order is %q, and was %q", got, was)
	}
	for where, changes := range map[string][2]func(*rtav1.Capability){
		"the capability": {
			func(c *rtav1.Capability) { saying(c, later, "a") }, func(c *rtav1.Capability) { saying(c, later, "b") }},
		"an input": {
			func(c *rtav1.Capability) { saying(c.Inputs[0], later, "a") }, func(c *rtav1.Capability) { saying(c.Inputs[1], later, "a") }},
		"a bound": {
			func(c *rtav1.Capability) { saying(c.Inputs[1].Max, later, "100") },
			func(c *rtav1.Capability) { saying(c.Inputs[1].Max, later, "100000000") }},
		"a role of an input": {
			func(c *rtav1.Capability) { c.Inputs[0].Endpoint = later }, func(c *rtav1.Capability) { c.Inputs[0].Endpoint = other }},
		"the class": {
			func(c *rtav1.Capability) { c.Safety = later }, func(c *rtav1.Capability) { c.Safety = other }},
	} {
		if one, two := of(changes[0]), of(changes[1]); len(one) == 0 || same(one, two) {
			t.Errorf("%s says something else and is kept as %q both times", where, one)
		}
	}
	// An input added above another does not move what the other one says.
	first := of(func(c *rtav1.Capability) { saying(c.Inputs[1], later, "a") })
	if got := of(func(c *rtav1.Capability) {
		saying(c.Inputs[1], later, "a")
		c.Inputs = append([]*rtav1.Field{{Name: "new"}}, c.Inputs...)
	}); !same(got, first) {
		t.Errorf("with an input added above it, it is kept as %q, and was %q", got, first)
	}
}
