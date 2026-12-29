package kv

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **A removed key is said to be removed by every call that looks for it.** `kv get
// tok` after `kv rm tok` answered that kv.list lists every key, and that list does
// not hold it, so the way back was in no answer a person met.
func TestARemovedKeyIsNamedAsRemovedByEveryCallOnIt(t *testing.T) {
	setup(t)
	setKeys(t, "tok", "plain")
	text(t, runRemove, map[string]any{"key": "tok"}, false)
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		back := "`" + sf.Call("kv.restore", keyArg("tok")) + "` brings it back"
		for name, c := range map[string]struct {
			run   plugin.Handler
			given map[string]any
		}{
			"get":    {runGet, map[string]any{"key": "tok"}},
			"show":   {runShow, map[string]any{"key": "tok"}},
			"env":    {runEnv, map[string]any{"key": []string{"plain", "tok"}}},
			"rename": {runRename, map[string]any{"key": "tok", "new-name": "other"}},
			"rm":     {runRemove, map[string]any{"key": "tok"}},
		} {
			_, err := c.run(context.Background(), req(c.given, false).WithSurface(sf))
			ve := view.AsError(err, "")
			if ve.Code != "kv.notfound" || !strings.HasPrefix(ve.Hint, "tok was removed ") || !strings.HasSuffix(ve.Hint, back) {
				t.Errorf("%s on %s: %s, hint %q, want it to say %s", name, sf, ve.Code, ve.Hint, back)
			}
		}
	}

	// One letter out is the same key looked for, when no live one is as near.
	if got := notFoundHint(t, plugin.SurfaceCLI, "tokk"); !strings.HasPrefix(got, "did you mean tok? It was removed ") ||
		!strings.HasSuffix(got, "`rta kv restore tok` brings it back") {
		t.Errorf("a removed key one letter away: %q", got)
	}
	set(t, "tokk", "v")
	if got := notFoundHint(t, plugin.SurfaceCLI, "tokkk"); got != "did you mean tokk? `rta kv list` lists every key" {
		t.Errorf("a live key as near as the removed one: %q", got)
	}
}

// The profile that names a removed entry is where the removal is met last and
// understood least. An agent, which that refusal may reach, is told nothing of it.
func TestAProfileOnARemovedEntrySaysHowItComesBack(t *testing.T) {
	setup(t)
	setKeys(t, "tok")
	text(t, runRemove, map[string]any{"key": "tok"}, false)
	t.Setenv(passphraseEnv, "correct horse battery staple")
	if _, verr := RevealAs(plugin.SurfaceCLI)("tok"); verr == nil || !strings.Contains(verr.Hint, "`rta kv restore tok` brings it back") {
		t.Errorf("a person's profile on a removed entry: %+v", verr)
	}
	if _, verr := Reveal("tok"); verr == nil || strings.Contains(verr.Hint+verr.Message, "removed") {
		t.Errorf("the answer an agent may read: %+v", verr)
	}
}

// A restore looks among the removed keys, and everything notFound offers is a live
// one, which the same call refuses.
func TestARestoreOfAWrongNameIsAnsweredWithTheRemovedOnes(t *testing.T) {
	setup(t)
	setKeys(t, "tok", "live", "prod/a", "prod/b")
	text(t, runRemove, map[string]any{"key": "tok"}, false)
	hint := func(sf plugin.Surface, key string) string {
		t.Helper()
		ve := refusal(t, runRestore, req(map[string]any{"key": key}, false).WithSurface(sf))
		if ve.Code != "kv.notfound" || ve.Input != "key" {
			t.Fatalf("restore %q: %+v", key, ve)
		}
		return ve.Hint
	}
	const listed = "`rta kv list --removed` lists what can be restored"
	for key, want := range map[string]string{
		"tk":      "did you mean tok? " + listed,
		"lives":   listed,
		"prod":    listed,
		"nothing": listed,
	} {
		if got := hint(plugin.SurfaceCLI, key); got != want {
			t.Errorf("restore %q: hint %q, want %q", key, got, want)
		}
	}
	if got := hint(plugin.SurfaceMCP, "tk"); !strings.Contains(got, plugin.SurfaceMCP.Call("kv.list", plugin.Arg{Name: "removed", Value: true})) {
		t.Errorf("the tool's own spelling: %q", got)
	}
}

// "`rta kv set` adds one" puts a new secret where the old one could have come back.
func TestAStoreOfRemovedKeysAloneSaysSo(t *testing.T) {
	setup(t)
	setKeys(t, "a", "b")
	text(t, runRemove, map[string]any{"key": "a"}, false)
	text(t, runRemove, map[string]any{"key": "b"}, false)
	const want = "No keys stored, and 2 removed keys can still be restored — `rta kv list --removed`"
	for name, h := range map[string]plugin.Handler{"list": runList, "tree": runTree, "env": runEnv} {
		v, err := h(context.Background(), req(nil, false).WithSurface(plugin.SurfaceCLI))
		if err != nil {
			t.Fatal(err)
		}
		var got string
		switch v := v.(type) {
		case view.Table:
			got = v.Empty
		case view.Tree:
			got = v.Empty
		case view.Text:
			got = v.Empty
		}
		if got != want {
			t.Errorf("kv %s over removed keys alone = %q, want %q", name, got, want)
		}
	}
}

// Tab offers a restore what it takes: a removed key, or with a revision a live one
// that has an earlier value.
func TestARestoreCompletesToWhatItCanRestore(t *testing.T) {
	setup(t)
	setKeys(t, "rotated", "once", "gone")
	set(t, "rotated", "second")
	text(t, runRemove, map[string]any{"key": "gone"}, false)
	offered := func(values map[string]any) []string {
		var names []string
		for _, c := range suggestRestorable(context.Background(), plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceCompletion)) {
			names = append(names, plugin.CandidateValue(c))
		}
		return names
	}
	if got := offered(nil); got != nil {
		t.Errorf("a store that would have to ask offered %q", got)
	}
	t.Setenv(passphraseEnv, "correct horse battery staple")
	if got := offered(nil); !slices.Equal(got, []string{"gone"}) {
		t.Errorf("restore completes to %q, want the removed key alone", got)
	}
	if got := offered(map[string]any{"revision": 1}); !slices.Equal(got, []string{"rotated"}) {
		t.Errorf("restore --revision 1 completes to %q, want the key that has one", got)
	}
}
