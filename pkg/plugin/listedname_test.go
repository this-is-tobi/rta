package plugin

import (
	"errors"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A name a stranger chooses is shown, not cleaned: the renderer strips an
// escape sequence from a cell, which turned `esc` ESC `[31mred` into `escred`,
// another and ordinary name. ListedName is what a plugin that lists keys or
// files hands its rows, and it agrees with the built-in listings by being the
// same rule.
func TestListedNameShowsAnOddNameAndLeavesAnOrdinaryOne(t *testing.T) {
	for name, want := range map[string]string{
		"reports/Annual Report.pdf": "reports/Annual Report.pdf",
		"esc\x1b[31mred":            `"esc\u001b[31mred"`,
		"line\nbreak":               `"line\nbreak"`,
		"bad\xffbyte":               `"bad\xffbyte"`,
		" leading":                  `" leading"`,
		"":                          `""`,
	} {
		if got := ListedName(name); got != want {
			t.Errorf("ListedName(%q) = %s, want %s", name, got, want)
		}
	}
}

// ReadListedName is ListedName read back, so a plugin answering a call that
// names something by its drawing can hand over the call on the name: an odd
// name comes back from its quoted cell, an ordinary one from itself, and a
// cell ListedName draws for no name — quotation marks around a name that
// reads as itself — reads as none.
func TestReadListedNameReadsAListedNameBack(t *testing.T) {
	for _, name := range []string{
		"reports/Annual Report.pdf", "esc\x1b[31mred", "line\nbreak", "bad\xffbyte", " leading", "",
		`"opens with a quote`, "zw" + string(rune(0x200b)), "tag" + string(rune(0xe0041)),
	} {
		cell := ListedName(name)
		if back, ok := ReadListedName(cell); !ok || back != name {
			t.Errorf("ReadListedName(%s) = %q, %v, want %q back", cell, back, ok, name)
		}
	}
	for _, cell := range []string{`"plain"`, `"a b"`} {
		if back, ok := ReadListedName(cell); ok {
			t.Errorf("ReadListedName(%s) = %q, a cell no list draws for a name", cell, back)
		}
	}
}

// drawnKey is the one key the store behind every Drawing test holds that does
// not read as itself, beside the same key in the folder app.
const drawnKey = "a\nb"

// keyDrawing answers acme's refusal that no key goes by a name, counting the
// lookups it makes in looked.
func keyDrawing(sf Surface, looked *int) Drawing {
	return Drawing{
		Code: "acme.key.notfound", Input: "key", What: "key",
		Exists: func(name string) bool {
			*looked++
			return name == drawnKey || name == "app/"+drawnKey
		},
		Retry: func(name string) string {
			return sf.Call("acme.key.get", Arg{Name: "key", Value: name, Positional: true})
		},
	}
}

func keyRefusal() *view.Error {
	return view.Errorf("acme.key.notfound", "no key by that name").WithInput("key").WithHint("acme.key.list lists every key")
}

func drawnHintOn(call string) string {
	return "`" + call + "` names it — a list draws a key that does not read as itself in quotes, " +
		"as a JSON string, and this is that drawing: the key is the string decoded"
}

// An agent shown a key only as its cell copies the cell, quotes and escapes
// included, and a call on that spelling names nothing: told the listing, it
// lists again and copies the same cell. The refusal hands over the call on the
// key the cell draws instead, spelled for the surface the call came through,
// and is otherwise the refusal it was.
func TestADrawingOfANameIsAnsweredWithTheCallOnTheName(t *testing.T) {
	var looked int
	for _, sf := range []Surface{SurfaceMCP, SurfaceCLI, SurfaceTUI} {
		req := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(sf)
		refusal := keyRefusal()
		got := view.AsError(keyDrawing(sf, &looked).Answer(refusal, req), "")
		want := drawnHintOn(sf.Call("acme.key.get", Arg{Name: "key", Value: drawnKey, Positional: true}))
		if got == nil || got.Hint != want || got.Code != refusal.Code || got.Message != refusal.Message || got.Input != "key" {
			t.Errorf("%s: answered %+v, want the refusal with the hint %q", sf, got, want)
		}
		if refusal.Hint != "acme.key.list lists every key" {
			t.Errorf("%s: answering changed the caller's refusal", sf)
		}
	}
	req := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(SurfaceMCP)
	if got := view.AsError(keyDrawing(SurfaceMCP, &looked).Answer(keyRefusal(), req), ""); got.Hint != drawnHintOn(`acme_key_get {"key":"a\nb"}`) {
		t.Errorf("an agent is handed %q", got.Hint)
	}
}

// vault lists a folder's entries by their names alone, so the call on one is
// the folder, the separator and the entry, and an agent copying an entry's
// cell writes its drawing after the folder.
func TestADrawingAfterTheSeparatorIsTheNameInTheFolder(t *testing.T) {
	var looked int
	d := keyDrawing(SurfaceMCP, &looked)
	d.After = "/"
	for given, want := range map[string]string{
		"app/" + ListedName(drawnKey): drawnHintOn(`acme_key_get {"key":"app/a\nb"}`),
		ListedName(drawnKey):          drawnHintOn(`acme_key_get {"key":"a\nb"}`),
		"app" + ListedName(drawnKey):  "acme.key.list lists every key",
	} {
		req := NewRequest(map[string]any{"key": given}, false, false).WithSurface(SurfaceMCP)
		if got := view.AsError(d.Answer(keyRefusal(), req), ""); got.Hint != want {
			t.Errorf("for %s the hint is %q, want %q", given, got.Hint, want)
		}
	}
}

// Everything else is the refusal it was: a value that is no drawing, which is
// not looked up at all; the drawing of a name nothing goes by either, as when
// it was removed since it was listed; another refusal, or one about another
// input; and no refusal at all.
func TestOnlyTheDrawingOfANameThatIsThereIsAnswered(t *testing.T) {
	var looked int
	d := keyDrawing(SurfaceMCP, &looked)
	plain := NewRequest(map[string]any{"key": "a b"}, false, false).WithSurface(SurfaceMCP)
	if got := d.Answer(keyRefusal(), plain); view.AsError(got, "").Hint != "acme.key.list lists every key" || looked != 0 {
		t.Errorf("a value that is no drawing was answered %v after %d lookups", got, looked)
	}
	drawn := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(SurfaceMCP)
	gone := NewRequest(map[string]any{"key": ListedName("c\nd")}, false, false).WithSurface(SurfaceMCP)
	for what, err := range map[string]error{
		"the drawing of a name nothing goes by": d.Answer(keyRefusal(), gone),
		"another refusal":                       d.Answer(view.Errorf("acme.denied", "no").WithInput("key"), drawn),
		"a refusal about another input":         d.Answer(keyRefusal().WithInput("folder"), drawn),
		"an error that is not a refusal":        d.Answer(errors.New("acme.key.notfound"), drawn),
	} {
		if got := view.AsError(err, ""); got.Hint == drawnHintOn(`acme_key_get {"key":"a\nb"}`) || got.Hint == drawnHintOn(`acme_key_get {"key":"c\nd"}`) {
			t.Errorf("%s was answered with a call: %q", what, got.Hint)
		}
	}
	if err := d.Answer(nil, drawn); err != nil {
		t.Errorf("no refusal became %v", err)
	}
}
