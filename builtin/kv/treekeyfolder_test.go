package kv

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A key that is also the prefix of others is two things: an entry and a
// folder. The tree built one node per label, so `a` beside `a/top` drew the
// folder alone and the entry was in the store, in the listing and in the count
// but not on the map.
func TestKVTreeDrawsAKeyThatIsAlsoAFolder(t *testing.T) {
	setup(t)
	setKeys(t, "a", "a/top", "a/b/c/deep")

	out, err := runTree(context.Background(), req(map[string]any{}, false))
	if err != nil {
		t.Fatal(err)
	}
	roots := out.(view.Tree).Roots
	var leaf, folder *view.Node
	for i := range roots {
		switch roots[i].Label {
		case "a":
			leaf = &roots[i]
		case "a/":
			folder = &roots[i]
		}
	}
	if leaf == nil || folder == nil {
		t.Fatalf("the entry and the folder must both be drawn, got %+v", roots)
	}
	if len(leaf.Children) != 0 {
		t.Errorf("the entry has children: %+v", leaf)
	}
	if folder.Detail != "2 keys" {
		t.Errorf("the folder counts %q, want the two keys under it", folder.Detail)
	}
}

// A tree is narrowed by folder as the listing is, so a store too big for one
// answer is read a folder at a time; a folder holding nothing says so.
func TestKVTreeDrawsOneFolder(t *testing.T) {
	setup(t)
	setKeys(t, "staging/db/password", "staging/token", "prod/token")

	out, err := runTree(context.Background(), req(map[string]any{"folder": "staging/"}, false))
	if err != nil {
		t.Fatal(err)
	}
	roots := out.(view.Tree).Roots
	if len(roots) != 1 || roots[0].Label != "staging/" || roots[0].Detail != "2 keys" {
		t.Fatalf("the tree of staging/ is %+v, want staging/ alone with its two keys", roots)
	}

	out, err = runTree(context.Background(), req(map[string]any{"folder": "dev"}, false))
	if err != nil {
		t.Fatal(err)
	}
	if tree := out.(view.Tree); len(tree.Roots) != 0 || tree.Empty == "" {
		t.Errorf("an empty folder drew %+v, want no roots and a sentence", tree)
	}
}

// **A key pressed on a leaf opens the key it is.** The tree draws the last segment of a
// name, quoted where it does not read as itself, and prod/token and staging/token are one
// label twice: what the key is handed is the whole name, which kv.show answers for. A
// folder is a name of nothing the store holds, and hands over none.
// Keys sort by their characters and a / is one among them, so what is beside a folder
// in the list may be neither in it nor after it: each folder is still one node, and
// counts what is in it.
func TestEachFolderOfTheTreeIsOneNodeWhateverSortsBesideIt(t *testing.T) {
	setup(t)
	setKeys(t, "a", "a-b/x", "a.b/c/d", "a.b/c/e", "a/x/k", "a/x-y", "a/x/l", "a/y", "a0/k", "b//c")
	v, err := runTree(context.Background(), req(map[string]any{}, false))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(at string, nodes []view.Node)
	walk = func(at string, nodes []view.Node) {
		for _, n := range nodes {
			if len(n.Children) > 0 {
				got = append(got, at+n.Label+" "+n.Detail)
				walk(at+n.Label, n.Children)
			}
		}
	}
	walk("", v.(view.Tree).Roots)
	want := []string{"a-b/ 1 key", "a.b/ 2 keys", "a.b/c/ 2 keys", "a/ 4 keys", "a/x/ 2 keys", "a0/ 1 key", "b/ 1 key", `b/""/ 1 key`}
	if !slices.Equal(got, want) {
		t.Errorf("folders = %q, want %q", got, want)
	}
}

func TestALeafOfTheTreeIsCalledByItsWholeKey(t *testing.T) {
	setup(t)
	odd := "prod/api " + string(rune(0x200b)) + "token"
	keys := []string{"db", "db/user", odd, "prod/token", "staging/token", "zone"}
	setKeys(t, keys...)

	for name, folder := range map[string]string{"the whole store": "", "one folder of it": "prod/"} {
		out, err := runTree(context.Background(), req(map[string]any{"folder": folder}, false))
		if err != nil {
			t.Fatal(err)
		}
		var called []string
		var walk func(nodes []view.Node)
		walk = func(nodes []view.Node) {
			for _, n := range nodes {
				if isFolder := strings.HasSuffix(n.Label, "/"); isFolder != (n.Ref == "") {
					t.Errorf("%s: %q is called %q", name, n.Label, n.Ref)
				}
				if n.Ref != "" {
					called = append(called, n.Ref)
				}
				walk(n.Children)
			}
		}
		walk(out.(view.Tree).Roots)
		want := slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !strings.HasPrefix(k, folder) })
		slices.Sort(called)
		slices.Sort(want)
		if !slices.Equal(called, want) {
			t.Errorf("%s calls its leaves %q, want %q", name, called, want)
		}
		for _, k := range called {
			if _, err := runShow(context.Background(), req(map[string]any{"key": k}, false)); err != nil {
				t.Errorf("%s: no page for %q: %v", name, k, err)
			}
		}
	}
}

// The one key on the tree opens the page of a key that shows none of its value, as enter
// on the list does: what reveals one is a key of that page, pressed there.
func TestTheTreeOpensAPageThatRevealsNothing(t *testing.T) {
	setup(t)
	secret := strings.Repeat("s3cret", 3)
	text(t, runSet, map[string]any{"key": "prod/token", "value": secret}, false)
	actions := treeCapability().Actions
	if len(actions) != 1 || actions[0].Key != "enter" || actions[0].Target != "kv.show" || actions[0].Source != plugin.ActionNode {
		t.Fatalf("the tree binds %+v, want enter on a node to kv.show alone", actions)
	}
	shown, err := runShow(context.Background(), req(map[string]any{"key": "prod/token"}, false))
	if err != nil {
		t.Fatal(err)
	}
	if body := fmt.Sprintf("%+v", shown); strings.Contains(body, secret) {
		t.Error("the page the tree opens holds the value")
	}
}
