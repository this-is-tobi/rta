package wire

import (
	"slices"
	"strconv"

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
func Unread(p *rtav1.Plugin) bool {
	return !unread("", p.ProtoReflect(), func(string, string) bool { return false })
}

// Later is what c says that this rta has no name for, as it arrived, under where in
// the capability it says it. It is what there is to compare two builds of a refused
// capability by: a restriction that asks for one person where it asked for three
// keeps its name, and its name is all that requires holds of it.
//
// What is said in one place is in no order, since a map is sent in none and arrives
// here as so many fields of one number. A map further inside something this rta
// cannot read still can arrive in another order and look like a change, which is the
// side to be wrong on.
func Later(c *rtav1.Capability) map[string][]string {
	later := map[string][]string{}
	unread("", c.ProtoReflect(), func(at, said string) bool {
		later[at] = append(later[at], said)
		return true
	})
	for _, said := range later {
		slices.Sort(said)
	}
	return later
}

// unread hands found each thing m says that this rta has no name for, and where it
// says it, until found answers false. It reports whether it went through all of m.
//
// A field the contract has retired is not one. A plugin built on an older SDK still
// sends it, and telling its operator that a newer rta reads it would send them after
// a release that never will.
func unread(at string, m protoreflect.Message, found func(at, said string) bool) bool {
	retired := m.Descriptor().ReservedRanges()
	for raw := m.GetUnknown(); len(raw) > 0; {
		number, _, n := protowire.ConsumeField(raw)
		if n < 0 {
			return found(at, string(raw))
		}
		if !retired.Has(number) && !found(at+"#"+strconv.Itoa(int(number)), string(raw[:n])) {
			return false
		}
		raw = raw[n:]
	}
	more := true
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		at := at + "." + string(f.Name())
		switch {
		case f.IsMap():
			v.Map().Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
				more = unreadValue(at+"["+k.String()+"]", f.MapValue(), v, found)
				return more
			})
		case f.IsList():
			for i := 0; i < v.List().Len() && more; i++ {
				item := v.List().Get(i)
				more = unreadValue(at+named(f, item), f, item, found)
			}
		default:
			more = unreadValue(at, f, v, found)
		}
		return more
	})
	return more
}

func unreadValue(at string, f protoreflect.FieldDescriptor, v protoreflect.Value, found func(at, said string) bool) bool {
	switch f.Kind() {
	case protoreflect.MessageKind:
		return unread(at, v.Message(), found)
	case protoreflect.EnumKind:
		return f.Enum().Values().ByNumber(v.Enum()) != nil || found(at, strconv.Itoa(int(v.Enum())))
	}
	return true
}

// named is where one message of a list stands: by its name, which every message a
// declaration lists has first, and not by its place, which moves when another is
// added above it.
func named(f protoreflect.FieldDescriptor, item protoreflect.Value) string {
	if f.Kind() != protoreflect.MessageKind {
		return ""
	}
	name := f.Message().Fields().ByNumber(1)
	if name == nil || name.Kind() != protoreflect.StringKind {
		return ""
	}
	return "[" + item.Message().Get(name).String() + "]"
}
