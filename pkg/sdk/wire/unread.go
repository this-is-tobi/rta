package wire

import (
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// Unread reports whether a declaration says something this rta has no name for,
// in it or in anything it holds: a field, or a value of an enumeration, added to
// the contract after this rta was built.
//
// It is what a declaration loses without being refused. Whatever must not be
// lost is named in requires (restrictions), so this is a heading, a key, a pace,
// and never the reason not to run something: it is worth one line where somebody
// asks what is odd about an installation, and no more.
//
// Read off the message and not kept by the decoding, which every rta does for
// every plugin at every start, for an answer one command gives.
func Unread(p *rtav1.Plugin) bool { return unread(p.ProtoReflect()) }

func unread(m protoreflect.Message) bool {
	if hasLaterField(m) {
		return true
	}
	found := false
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case f.IsMap():
			v.Map().Range(func(_ protoreflect.MapKey, v protoreflect.Value) bool {
				found = unreadValue(f.MapValue(), v)
				return !found
			})
		case f.IsList():
			for i := 0; i < v.List().Len() && !found; i++ {
				found = unreadValue(f, v.List().Get(i))
			}
		default:
			found = unreadValue(f, v)
		}
		return !found
	})
	return found
}

func unreadValue(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
	switch f.Kind() {
	case protoreflect.MessageKind:
		return unread(v.Message())
	case protoreflect.EnumKind:
		return f.Enum().Values().ByNumber(v.Enum()) == nil
	}
	return false
}

// hasLaterField reports whether m arrived with a field its message has none for.
//
// One the contract has retired does not count. A plugin built on an older SDK
// still sends it, and telling its operator that a newer rta reads it would send
// them after a release that never will.
func hasLaterField(m protoreflect.Message) bool {
	retired := m.Descriptor().ReservedRanges()
	for raw := m.GetUnknown(); len(raw) > 0; {
		number, _, n := protowire.ConsumeField(raw)
		if n < 0 || !retired.Has(number) {
			return true
		}
		raw = raw[n:]
	}
	return false
}
