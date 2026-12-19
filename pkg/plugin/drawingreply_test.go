package plugin

import (
	"errors"
	"reflect"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func lookAlikeOn(call string) view.Error {
	return view.Error{
		Code:     "acme.key.alike",
		Message:  "this is the key named with the quotation marks, as written; a list draws another key the same way",
		Hint:     "`" + call + "` names that one, the string decoded",
		Input:    "key",
		Advisory: true,
	}
}

// A key whose own name is a list's drawing of another key is answered for,
// and an agent that copied the other key's cell is handed this one's value as
// plainly as the one it meant. The answer says so beside the value, with the
// call on the other key, and is otherwise the answer it was.
func TestAnAnswerForANameThatIsAnotherNamesDrawingSaysSo(t *testing.T) {
	var looked int
	d := keyDrawing(SurfaceMCP, &looked)
	req := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(SurfaceMCP)
	own := view.Error{Code: "acme.key.stale", Message: "read from a replica", Advisory: true}
	value := view.KeyValue{Pairs: []view.Pair{{Key: "value", Value: "v"}}, Warnings: []view.Error{own}}
	got, err := d.Reply(value, nil, req)
	if err != nil {
		t.Fatal(err)
	}
	want := value
	want.Warnings = []view.Error{own, lookAlikeOn(`acme_key_get {"key":"a\nb"}`)}
	if !reflect.DeepEqual(got, view.View(want)) {
		t.Errorf("answered %#v, want %#v", got, want)
	}
	if len(value.Warnings) != 1 {
		t.Errorf("replying changed the caller's answer: %v", value.Warnings)
	}
	// A write with nothing to show says it all the same.
	if got, _ := d.Reply(nil, nil, req); !reflect.DeepEqual(view.WarningsOf(got), []view.Error{lookAlikeOn(`acme_key_get {"key":"a\nb"}`)}) {
		t.Errorf("nothing to show answered %#v", got)
	}
}

// A refusal is answered as Answer answers it, and the view handed with it is
// kept.
func TestAReplyToARefusalIsTheAnswerToIt(t *testing.T) {
	var looked int
	d := keyDrawing(SurfaceMCP, &looked)
	req := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(SurfaceMCP)
	partial := view.Text{Body: "partial"}
	v, err := d.Reply(partial, keyRefusal(), req)
	if got := view.AsError(err, ""); got == nil || got.Hint != drawnHintOn(`acme_key_get {"key":"a\nb"}`) {
		t.Errorf("the refusal was answered %v", err)
	}
	if !reflect.DeepEqual(v, view.View(partial)) {
		t.Errorf("the view handed with the refusal became %#v", v)
	}
}

// Nothing is said, and nothing is looked up past what has to be: a value that
// is no drawing; the drawing of a name nothing goes by; a dry run, which
// connects to nothing it does not have to; and a look that fails, which finds
// nothing.
func TestAReplyLooksOnlyForTheDrawingOfANameThatIsThere(t *testing.T) {
	var looked int
	d := keyDrawing(SurfaceMCP, &looked)
	value := view.Text{Body: "v"}
	plain := NewRequest(map[string]any{"key": "a b"}, false, false).WithSurface(SurfaceMCP)
	if got, _ := d.Reply(value, nil, plain); !reflect.DeepEqual(got, view.View(value)) || looked != 0 {
		t.Errorf("a value that is no drawing answered %#v after %d lookups", got, looked)
	}
	dry := NewRequest(map[string]any{"key": ListedName(drawnKey)}, true, false).WithSurface(SurfaceMCP)
	if got, _ := d.Reply(value, nil, dry); !reflect.DeepEqual(got, view.View(value)) || looked != 0 {
		t.Errorf("a dry run answered %#v after %d lookups", got, looked)
	}
	gone := NewRequest(map[string]any{"key": ListedName("c\nd")}, false, false).WithSurface(SurfaceMCP)
	if got, _ := d.Reply(value, nil, gone); !reflect.DeepEqual(got, view.View(value)) {
		t.Errorf("the drawing of a name nothing goes by answered %#v", got)
	}
	d.Exists = nil
	drawn := NewRequest(map[string]any{"key": ListedName(drawnKey)}, false, false).WithSurface(SurfaceMCP)
	if got, _ := d.Reply(value, nil, drawn); !reflect.DeepEqual(got, view.View(value)) {
		t.Errorf("a drawing with no way to look answered %#v", got)
	}
	if _, err := d.Reply(nil, errors.New("boom"), drawn); err == nil || err.Error() != "boom" {
		t.Errorf("an error that is not a refusal became %v", err)
	}
}
