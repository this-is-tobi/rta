package kv

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A key spelled as another's drawing is one an agent reaches by copying the
// other's cell as it reads: the store holding "a<LF>b" and the six letters of
// its drawing would hand kv_rm on the drawing the second key while the first
// stays. The quotation mark that opens every quoted drawing never opens a key,
// on any path a name enters by; one inside a name is an ordinary character.
func TestAKeyNeverOpensWithAQuotationMark(t *testing.T) {
	setup(t)
	drawn := plugin.ListedName("a\nb")
	for _, key := range []string{drawn, `"plain"`, `"`, `"open`} {
		_, err := runSet(context.Background(), req(map[string]any{"key": key, "value": "v"}, false))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kv.set.quoted" {
			t.Errorf("kv set %q: err = %v, want kv.set.quoted", key, err)
		}
	}
	for _, key := range []string{`a"b`, `say "hi"`, `x"`} {
		text(t, runSet, map[string]any{"key": key, "value": "v"}, false)
	}
	set(t, "a\nb", "real")
	_, err := runRename(context.Background(), req(map[string]any{"key": "a\nb", "new-name": drawn}, false))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kv.set.quoted" {
		t.Errorf("kv rename onto %q: err = %v, want kv.set.quoted", drawn, err)
	}
	if _, verr := Store(drawn, "v", "", "profile:x"); verr == nil || verr.Code != "kv.set.quoted" {
		t.Errorf("the TUI's credential action stored %q: %v, want kv.set.quoted", drawn, verr)
	}
	// The other two shapes set and rename refuse were never checked on this
	// path either.
	for key, code := range map[string]string{" padded": "kv.set.padded", "folder/": "kv.set.foldername"} {
		if _, verr := Store(key, "v", "", "profile:x"); verr == nil || verr.Code != code {
			t.Errorf("the TUI's credential action stored %q: %v, want %s", key, verr, code)
		}
	}
}

// A call on a key's drawing — the cell copied, quotes and escapes and all —
// names no key, and the answer hands over the call on the key it draws, as
// the caller's surface spells it: told only that kv_list lists every key, an
// agent read the list again and copied the same cell. The call is the one
// that was made, its other inputs kept: --purge stays on a removal, the new
// name on a rename, the other keys on an export.
func TestACallOnAKeysDrawingIsHandedTheCallOnTheKey(t *testing.T) {
	setup(t)
	name := "a\nb"
	set(t, name, "real")
	set(t, "plain", "p")
	drawn := plugin.ListedName(name)
	if drawn == name {
		t.Fatalf("%q reads as itself, so it tests nothing", name)
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceCLI, plugin.SurfaceTUI} {
		for _, tc := range []struct {
			run   plugin.Handler
			given map[string]any
			want  string
		}{
			{runGet, map[string]any{"key": drawn}, sf.Call("kv.get", keyArg(name))},
			{runShow, map[string]any{"key": drawn}, sf.Call("kv.show", keyArg(name))},
			{runHistory, map[string]any{"key": drawn}, sf.Call("kv.history", keyArg(name))},
			{runRemove, map[string]any{"key": drawn, "purge": true},
				sf.Call("kv.rm", keyArg(name), plugin.Arg{Name: "purge", Value: true})},
			{runRename, map[string]any{"key": drawn, "new-name": "moved"},
				sf.Call("kv.rename", keyArg(name), plugin.Arg{Name: "new-name", Value: "moved", Positional: true})},
			{runEnv, map[string]any{"key": []string{"plain", drawn}},
				sf.Call("kv.env", plugin.Arg{Name: "key", Value: []string{"plain", name}, Positional: true})},
		} {
			_, err := tc.run(context.Background(), req(tc.given, false).WithSurface(sf))
			ve := view.AsError(err, "")
			if ve.Code != "kv.notfound" || !strings.Contains(ve.Hint, "`"+tc.want+"`") ||
				!strings.Contains(ve.Hint, "JSON string") {
				t.Errorf("%s on the drawing: %s, hint %q, want it to hand over `%s`", sf, ve.Code, ve.Hint, tc.want)
			}
		}
	}
	if get(t, name) != "real" {
		t.Fatal("a call on the drawing changed the key it draws")
	}

	// The drawing of a removed key is answered the same way, with the call
	// that brings it back.
	text(t, runRemove, map[string]any{"key": name}, false)
	_, err := runRestore(context.Background(), req(map[string]any{"key": drawn}, false).WithSurface(plugin.SurfaceMCP))
	if ve := view.AsError(err, ""); !strings.Contains(ve.Hint, plugin.SurfaceMCP.Call("kv.restore", keyArg(name))) {
		t.Errorf("restore on the drawing of a removed key: hint %q, want the call on the key", ve.Hint)
	}

	// Nothing is suggested for a drawing of no key the store holds, nor for
	// quotation marks around a name that reads as itself, which no list
	// draws.
	for _, key := range []string{plugin.ListedName("gone\n"), `"plain"`} {
		_, err := runGet(context.Background(), req(map[string]any{"key": key}, false).WithSurface(plugin.SurfaceMCP))
		if ve := view.AsError(err, ""); ve.Code != "kv.notfound" || strings.Contains(ve.Hint, "JSON string") {
			t.Errorf("get %q: %s, hint %q, want a not-found with no drawing named", key, ve.Code, ve.Hint)
		}
	}
}
