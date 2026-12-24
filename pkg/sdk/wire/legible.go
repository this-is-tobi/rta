package wire

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// legible makes m a message the wire can carry: each byte in a string of it that begins no
// character becomes U+FFFD, one for each byte, as encoding/json writes it and the terminal
// draws it for a built-in. It reports how many strings held one.
//
// **A string that is not UTF-8 is refused with the message it is in.** One file, key or row
// whose name or value somebody wrote in another encoding failed the whole answer, as an
// error about talking to the plugin, on every surface and for every plugin that shows what
// it did not write.
//
// What is handed back and not only read is never sent changed: a name a key acts on
// (namesDrawn, rowsToProto, nodeRef) and the place a list resumes from (cursorToProto).
//
// Written into a list or a map of its own, never into the one m holds: that is the one the
// handler answered with, which it may keep and answer another call with meanwhile.
func legible(m protoreflect.Message) (lost int) {
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case f.IsMap():
			lost += legibleKeys(m, f, v.Map())
		case f.IsList() && f.Kind() == protoreflect.StringKind:
			var changed protoreflect.List
			for i := range v.List().Len() {
				s, was := legibleString(v.List().Get(i).String())
				if !was {
					continue
				}
				if lost++; changed == nil {
					changed = copied(m, f, v.List())
				}
				changed.Set(i, protoreflect.ValueOfString(s))
			}
			if changed != nil {
				m.Set(f, protoreflect.ValueOfList(changed))
			}
		case f.IsList() && f.Kind() == protoreflect.MessageKind:
			for i := range v.List().Len() {
				lost += legible(v.List().Get(i).Message())
			}
		case f.IsList():
		case f.Kind() == protoreflect.MessageKind:
			lost += legible(v.Message())
		case f.Kind() == protoreflect.StringKind:
			if s, was := legibleString(v.String()); was {
				lost++
				m.Set(f, protoreflect.ValueOfString(s))
			}
		}
		return true
	})
	return lost
}

// legibleKeys leaves out the entries of the map f of m whose name is not text. The one map a
// view has is its numbers, each named with a word the plugin's author chose.
func legibleKeys(m protoreflect.Message, f protoreflect.FieldDescriptor, entries protoreflect.Map) (lost int) {
	kept := m.NewField(f).Map()
	entries.Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
		if name, ok := k.Interface().(string); ok && !utf8.ValidString(name) {
			lost++
		} else {
			kept.Set(k, v)
		}
		return true
	})
	if lost > 0 {
		m.Set(f, protoreflect.ValueOfMap(kept))
	}
	return lost
}

// copied is a list of its own for field f of m, holding what l does.
func copied(m protoreflect.Message, f protoreflect.FieldDescriptor, l protoreflect.List) protoreflect.List {
	out := m.NewField(f).List()
	for i := range l.Len() {
		out.Append(l.Get(i))
	}
	return out
}

// legibleString is s as legible sends it, and whether that is not s.
func legibleString(s string) (sent string, changed bool) {
	if utf8.ValidString(s) {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s) + utf8.UTFMax)
	for _, r := range s {
		b.WriteRune(r)
	}
	return b.String(), true
}

// sayLegible makes the view an answer is sent as one the wire can carry, and says in it
// what of the answer is not as the handler gave it.
//
// Said, because the reader cannot tell otherwise: a value read off the screen or copied
// from it is another one than what is stored, and a file written from it is another file.
// Not advisory, for the same reason: part of the answer did not come.
func sayLegible(v *rtav1.View) {
	m := v.ProtoReflect()
	lost := legible(m)
	if lost == 0 {
		return
	}
	kind := m.Get(m.WhichOneof(m.Descriptor().Oneofs().ByName("kind"))).Message()
	if warnings := kind.Descriptor().Fields().ByName("warnings"); warnings != nil {
		kind.Mutable(warnings).List().Append(protoreflect.ValueOfMessage(ErrorToProto(notText(lost)).ProtoReflect()))
	}
}

func notText(lost int) *view.Error {
	what := "a value here holds"
	if lost > 1 {
		what = strconv.Itoa(lost) + " values here hold"
	}
	return view.Errorf("plugin.view.text", "%s bytes that are not text, each shown as \ufffd", what).
		WithHint("what is shown is not the value as it is stored: do not copy it from here")
}

// cursorToProto is where a list goes on from, and nothing for a place that is not text, with
// what to say of the list then: the reader hands the cursor back, and one that was changed
// on the way resumes the list somewhere else.
func cursorToProto(c *view.Cursor) (*rtav1.Cursor, []*rtav1.Error) {
	switch {
	case c == nil:
		return nil, nil
	case !utf8.ValidString(c.Next):
		return nil, []*rtav1.Error{ErrorToProto(view.Errorf("plugin.view.cursor",
			"the list goes on, and where from is a name that is not text").
			WithHint("a narrower call reaches the rest"))}
	}
	return &rtav1.Cursor{Next: c.Next, Input: c.Input}, nil
}
