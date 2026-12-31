package wire

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// kindOfValue is what a host does with a value in a form it has no field for.
const kindOfValue = "a value given in it is none: an input with no default, and a bound the capability is refused for (unreadable)"

// ignorable is every field of a plugin's declaration that a host built without it
// may drop, and what that host does in its place. Everything else is a
// restriction, and is in restrictions.
//
// Named as requires names them: a capability's own fields bare, and those of what
// it holds after the field that holds it, "inputs.config". What the plugin says
// around its capabilities is under "plugin.", which no requires can name. A
// message held in more than one place is under the first.
var ignorable = map[string]string{
	"id":              "the capability's name, which every host reads",
	"summary":         "words",
	"description":     "words",
	"agent":           "words: an agent is told the description instead",
	"title":           "words: a tile is headed by the id",
	"keywords":        "words a search matches",
	"examples":        "calls to show",
	"safety":          "every host reads it, and refuses a class it does not know by its number",
	"idempotent":      "a promise to the caller: without it a call is not repeated",
	"min_width":       "drawing",
	"detailed":        "drawing: the full page is the compact one",
	"flash":           "drawing: the confirmation gets a page of its own",
	"copy":            "a key that copies nothing",
	"primary":         "a pipe is handed the whole answer",
	"live":            "a view that is not run again under its reader",
	"refresh_seconds": "a pace: the host keeps its own",
	"keep":            "an answer that is not on the disk, and a slow tile left unrun as the TUI opens",
	"has_prefill":     "an edit form that opens empty",
	"inputs":          "every host reads them, and each field of one is below",
	"actions":         "keys a result does not offer",
	"strict_actions":  "keys a result does not offer",
	"strict_places":   "the order of keys: those it knows are offered in another",
	"toggles":         "keys a result does not offer",
	"requires":        "this list",

	"inputs.name":         "the input's name, which every host reads",
	"inputs.type":         "every host reads it, and refuses a type it does not know by its number",
	"inputs.help":         "words",
	"inputs.group":        "the heading of a form",
	"inputs.short":        "a flag with no one-letter form",
	"inputs.positional":   "a flag instead of a place on the command line",
	"inputs.default":      "an input shown with no value; the handler is told none was given",
	"inputs.has_suggest":  "a box that offers no values",
	"inputs.config":       "a setting the operator's file does not fill",
	"inputs.env_fallback": "a value the environment does not fill",
	"inputs.file":         "a mapping onto a file, which the host refuses",
	"inputs.checkout":     "a value the checkout does not fill",
	"inputs.remote":       "a box a form about this machine shows and need not",
	"inputs.with":         "a box a form shows on its own",
	"inputs.reads_pipe":   "the input is required on the CLI too, and no pipe is read for it",

	"inputs.default.string_value":             kindOfValue,
	"inputs.default.int_value":                kindOfValue,
	"inputs.default.float_value":              kindOfValue,
	"inputs.default.bool_value":               kindOfValue,
	"inputs.default.string_list_value":        kindOfValue,
	"inputs.default.string_list_value.values": kindOfValue,
	"inputs.default.file_content":             "a call's and never a declaration's",
	"inputs.default.file_content.content":     "a call's and never a declaration's",

	"actions.key":       "a key a result does not offer",
	"actions.label":     "words",
	"actions.target":    "a key that opens nothing: what it opens is held to its own declaration",
	"actions.source":    "the form of the target opens empty",
	"actions.bare":      "the form of the target opens, where the call would have been made",
	"actions.seed":      "the form of the target asks for what it was not given",
	"actions.section":   "a key offered on the only list of a page",
	"actions.under":     "a key a result does not offer: an action with one is among strict_actions",
	"actions.confirm":   "a key a result does not offer: an action with it is among strict_actions",
	"actions.from_page": "a key a result does not offer: an action with one is among strict_actions",
	"toggles.key":       "a key a result does not offer",
	"toggles.label":     "words",
	"toggles.input":     "a key that flips nothing: what it flips is held to its own declaration",
	"examples.title":    "words",
	"examples.values":   "a call shown without them",

	"plugin.name":         "the plugin's name, which every host reads",
	"plugin.summary":      "words",
	"plugin.version":      "words: nothing resolves through it",
	"plugin.capabilities": "every host reads them, and each field of one is above",
	"plugin.needs":        "nothing is given that nobody asked for, and a host refuses a plugin that needs what it does not know",
	"plugin.renamed":      "words: an old key is refused without the name of the new one",
	"plugin.runs":         "words: a statement, and not a permission",
	"plugin.runs.name":    "words",
	"plugin.runs.setting": "words",
}

// declaredFields is every field a plugin's declaration can set, in whatever it is
// made of, named as ignorable names them.
func declaredFields() map[string]bool {
	declared, seen := map[string]bool{}, map[protoreflect.FullName]bool{}
	var walk func(prefix string, d protoreflect.MessageDescriptor)
	walk = func(prefix string, d protoreflect.MessageDescriptor) {
		if seen[d.FullName()] {
			return
		}
		seen[d.FullName()] = true
		for i := range d.Fields().Len() {
			f := d.Fields().Get(i)
			name := prefix + string(f.Name())
			declared[name] = true
			if f.IsMap() {
				f = f.MapValue()
			}
			if f.Message() != nil {
				walk(name+".", f.Message())
			}
		}
	}
	walk("", (&rtav1.Capability{}).ProtoReflect().Descriptor())
	walk("plugin.", (&rtav1.Plugin{}).ProtoReflect().Descriptor())
	return declared
}

// Every field of a declaration is one or the other, and which it is has to be
// decided where the field is added: a restriction nobody listed is dropped by
// every rta built before it, and the capability runs there unrestricted while
// its author believes it cannot.
func TestEveryFieldOfADeclarationIsARestrictionOrSafeToIgnore(t *testing.T) {
	declared := declaredFields()
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		_, ignored := ignorable[name]
		switch restricts := slices.Contains(restrictions, name); {
		case restricts && ignored:
			t.Errorf("%s is listed as a restriction and as safe to ignore", name)
		case strings.HasPrefix(name, "plugin.") && !ignored:
			t.Errorf("%s is new to what a plugin says around its capabilities, and an rta built before it drops it "+
				"without a word.\nNo list can name it to that rta, since requires is a capability's and a capability is "+
				"what it refuses. Decide what that rta should do with a plugin that sets it:\n"+
				"  - refuse, when the field narrows who may call something, what a caller may hand it or what a host runs "+
				"unasked: put it on each capability it is about, where requires names it;\n"+
				"  - run it all the same, when all that is lost is words, drawing or a convenience: add %q to ignorable in "+
				"this file, saying what the older rta does instead.", name, name)
		case !restricts && !ignored:
			t.Errorf("%s is new to a capability's declaration, and an rta built before it drops it without a word.\n"+
				"Decide what that rta should do with a capability that sets it:\n"+
				"  - refuse to run it, when the field narrows who may call the capability, what a caller may hand it or "+
				"what a host runs unasked: add %q to restrictions in declaration.go, and the SDK names it in requires;\n"+
				"  - run it all the same, when all that is lost is words, drawing or a convenience: add it to ignorable "+
				"in this file, saying what the older rta does instead.", name, name)
		}
	}
	for _, name := range slices.Concat(restrictions, slices.Sorted(maps.Keys(ignorable))) {
		if !declared[name] {
			t.Errorf("%s is listed and no declaration has a field of that name", name)
		}
	}
}

// The SDK names what a declaration sets, so an author writes nothing, and names
// only that: a name for a restriction nobody made would keep the capability off
// an older rta for nothing.
func TestADeclarationNamesTheRestrictionsItMakes(t *testing.T) {
	plain := plugin.Capability{ID: "demo.thing.show", Summary: "show it", Title: "thing", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Help: "which", Positional: true, Default: "a"}}}
	if got := CapabilityToProto(plain).GetRequires(); len(got) != 0 {
		t.Errorf("a capability that restricts nothing requires %v", got)
	}

	gated := plain
	gated.NeedsGrant, gated.Scope = true, "key"
	gated.Inputs = append(slices.Clone(plain.Inputs),
		plugin.Field{Name: "token", Type: plugin.Secret, Local: true},
		plugin.Field{Name: "pass", Type: plugin.Secret, Local: true})
	if got, want := CapabilityToProto(gated).GetRequires(), []string{"needs_grant", "scope", "inputs.local"}; !slices.Equal(got, want) {
		t.Errorf("it requires %v, want %v", got, want)
	}

	// The fixture sets every field there is, so it names every restriction.
	all := CapabilityToProto(fullDeclaration().Capabilities[0]).GetRequires()
	for _, name := range restrictions {
		if !slices.Contains(all, name) {
			t.Errorf("a declaration that sets %s does not say so: %v", name, all)
		}
	}
}

// A restriction this host was built without is reported by its name, and one it
// knows is not: what is said about it is what an operator is told, and what the
// host refuses the capability for.
func TestARestrictionThisHostDoesNotKnowIsReportedByName(t *testing.T) {
	sent := CapabilityToProto(plugin.Capability{ID: "demo.thing.wipe", Summary: "wipe it", Safety: plugin.Destructive, NeedsGrant: true})
	sent.Requires = append(sent.Requires, "two_person", "inputs.sealed")
	c, unknown := CapabilityFromProto(crossed(t, sent))
	if want := []string{`the restriction "two_person"`, `the restriction "inputs.sealed"`}; !slices.Equal(unknown, want) {
		t.Errorf("it is reported as %q, want %q", unknown, want)
	}
	if c.ID != "demo.thing.wipe" || !c.NeedsGrant {
		t.Errorf("what this host does know did not decode: %+v", c)
	}
}

// A host that knows a restriction by its name may still be older than the value
// it is given: a bound of a kind added since, a part of the address added since.
// The name is then no reason to refuse anything and the restriction is lost all
// the same, so the value is asked about too. Walked off the list, so a
// restriction that joins it with values of its own has to be read here as well.
func TestARestrictionWhoseValueThisHostCannotReadIsReported(t *testing.T) {
	asked := 0
	for _, name := range restrictions {
		sent := CapabilityToProto(plugin.Capability{ID: "demo.thing.wipe", Summary: "wipe it", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "key", Type: plugin.Int}, {Name: "limit", Type: plugin.Int, Min: 1, Max: 9}}})
		m, path := sent.ProtoReflect(), name
		if rest, nested := strings.CutPrefix(name, "inputs."); nested {
			m, path = sent.Inputs[0].ProtoReflect(), rest
		}
		field := m.Descriptor().Fields().ByName(protoreflect.Name(path))
		switch {
		case field.IsList():
			continue
		case field.Kind() == protoreflect.EnumKind:
			m.Set(field, protoreflect.ValueOfEnum(99))
		case field.Kind() == protoreflect.MessageKind:
			later := m.NewField(field).Message()
			later.SetUnknown(newerField(nil, 90))
			m.Set(field, protoreflect.ValueOfMessage(later))
		default:
			// A switch or a name, which there is one way to write.
			continue
		}
		asked++
		if _, unknown := CapabilityFromProto(crossed(t, sent)); len(unknown) != 1 ||
			!strings.Contains(unknown[0], path) || !strings.Contains(unknown[0], `input "key"`) {
			t.Errorf("a value of %s this host cannot read is reported as %q", name, unknown)
		}
	}
	if asked == 0 {
		t.Error("no restriction has a value a host may be too old to read, so nothing was asked")
	}
	// A bound nobody gave is not one this host cannot read, and nor is one it can.
	if _, unknown := CapabilityFromProto(crossed(t, CapabilityToProto(fullDeclaration().Capabilities[0]))); len(unknown) != 0 {
		t.Errorf("a declaration this host reads whole is reported as %q", unknown)
	}
}

// The name is the plugin's own text and goes to a terminal, so it is quoted and
// kept to a length: an escape in it would be acted on, and a long one would be
// the whole screen.
func TestTheNameOfAnUnknownRestrictionIsSafeToPrint(t *testing.T) {
	sent := CapabilityToProto(plugin.Capability{ID: "demo.thing.wipe", Summary: "wipe it", Safety: plugin.Read})
	sent.Requires = []string{"\x1b[31mred\nline" + strings.Repeat("x", 4096)}
	_, unknown := CapabilityFromProto(crossed(t, sent))
	if len(unknown) != 1 || strings.ContainsAny(unknown[0], "\x1b\n") || utf8.RuneCountInString(unknown[0]) > 120 {
		t.Errorf("it is reported as %q", unknown)
	}
}

// A safety class or an input's type that is newer than this host is reported
// beside the restrictions, for the same end. One that is not given at all is
// not newer, it is wrong, and is left for validation to refuse with the plugin.
func TestAClassOrATypeThisHostDoesNotKnowIsReported(t *testing.T) {
	sent := CapabilityToProto(plugin.Capability{ID: "demo.thing.wipe", Summary: "wipe it", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "key", Type: plugin.String}, {Name: "shape", Type: plugin.String}}})
	sent.Safety, sent.Inputs[1].Type = rtav1.Safety(99), rtav1.FieldType(99)
	if _, unknown := CapabilityFromProto(crossed(t, sent)); !reflect.DeepEqual(unknown,
		[]string{"a safety class", `a type for its input "shape"`}) {
		t.Errorf("they are reported as %q", unknown)
	}
	sent.Safety, sent.Inputs[1].Type = rtav1.Safety_SAFETY_UNSPECIFIED, rtav1.FieldType_FIELD_TYPE_UNSPECIFIED
	c, unknown := CapabilityFromProto(crossed(t, sent))
	if len(unknown) != 0 || c.Safety != "" || c.Inputs[1].Type != "" {
		t.Errorf("a class and a type nobody gave came back as %q and %q, reported as %q", c.Safety, c.Inputs[1].Type, unknown)
	}
}

// A host built before a plugin could have a piped input reads the declaration without
// the marker, and has to be told something it keeps to: that the input is required,
// everywhere. Told nothing, it would run the handler with the input empty.
func TestAHostThatReadsNoPipeRequiresTheInput(t *testing.T) {
	sent := FieldToProto(plugin.Field{Name: "text", Type: plugin.Text, Help: "the text", Piped: true})
	if !sent.GetReadsPipe() || !sent.GetRequired() {
		t.Fatalf("it is sent as reads_pipe %v, required %v", sent.GetReadsPipe(), sent.GetRequired())
	}
	if f, _ := FieldFromProto(crossed(t, sent)); !f.Piped || f.Required {
		t.Errorf("this host reads it as Piped %v, Required %v", f.Piped, f.Required)
	}
	sent.ReadsPipe = false // what is left of it for that host
	if f, _ := FieldFromProto(crossed(t, sent)); f.Piped || !f.Required {
		t.Errorf("an older host reads it as Piped %v, Required %v", f.Piped, f.Required)
	}
	for _, f := range []plugin.Field{{Name: "a", Type: plugin.Text}, {Name: "a", Type: plugin.Text, Required: true}} {
		if got, _ := FieldFromProto(crossed(t, FieldToProto(f))); got.Required != f.Required || got.Piped {
			t.Errorf("an input that reads no pipe came back as Piped %v, Required %v, want Required %v",
				got.Piped, got.Required, f.Required)
		}
	}
}

// A plugin written without the SDK names its restrictions by hand, from the list on
// the page: one missing there is a field its author sets and nobody told them to name.
func TestTheProtocolPageNamesEveryRestriction(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/40-plugins/26-the-plugin-protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range restrictions {
		if !strings.Contains(string(raw), "`"+name+"`") {
			t.Errorf("the page does not name %s", name)
		}
	}
}
