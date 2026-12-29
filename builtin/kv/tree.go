package kv

import (
	"context"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/levels"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kv.tree draws the store by the folders its names share.
//
// A key may contain slashes, and the store already treats what comes before
// one as a folder — `rta grant allow kv.get staging/` covers everything under
// it, and a name ending in a slash is refused for naming a folder rather than
// an entry. This is that convention made visible, the way `vault kv tree`
// shows a mount: names and kinds, never values, which is what keeps it a
// Read beside `kv list`. A store with no slashes in it is one folder of
// leaves, and says so by looking like one.
//
// No input bounds it, unlike the other trees, because this store is on the
// local disk and its whole listing is what `kv list` already prints. Narrowed by
// folder as `kv list` is, and held to what an answer over MCP holds by closing
// the folders below the last level that fits (levels.Fit): a store of a few
// thousand keys drew a tree past it, which was refused.
func treeCapability() plugin.Capability {
	return plugin.Capability{
		ID: "kv.tree", Title: "Folders", Summary: "The store as a tree of the folders its keys share",
		Safety: plugin.Read, Idempotent: true,
		Description: "Keys named with slashes — `staging/db/password`, `prod/deploy-key` — are " +
			"drawn as the folders they share, each leaf labelled with its kind. Names only, " +
			"never values, the same line `kv.list` draws. A grant for `kv.get` scoped to staging/ is " +
			"how one of those folders becomes a grant's scope, so this is also the map of what " +
			"such a grant covers.",
		Inputs: unlockFields(folderField),
		// The page of a key and nothing that shows its value: the tree is a map, and
		// what is done to a key is done from the page or from the list.
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "kv.show", Source: plugin.ActionNode}},
		Run:     runTree,
	}
}

func runTree(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := openToRead(ctx, req)
	if verr != nil {
		return nil, verr
	}
	// As kv.list reads it: "db" and "db/" both name the folder.
	folder := strings.TrimSuffix(strings.TrimSpace(req.String("folder")), "/")
	names := make([]string, 0, len(s.Entries))
	for k := range s.Entries {
		if folder == "" || strings.HasPrefix(k, folder+"/") {
			names = append(names, k)
		}
	}
	// An empty store is a tree with no roots — an empty array, not a
	// missing one, so `jq '.roots[]'` yields nothing and exits 0 — with the
	// sentence beside it for a person: see view.Tree.Empty. It answered with
	// that sentence as a Text view, which a parser met in place of the tree.
	if len(names) == 0 {
		empty := emptyList(req.Surface(), len(s.Entries), len(s.Removed), folder, "", "")
		// A key named where a folder goes holds no keys, and said so as an
		// empty folder: `kv tree prod/db/password` answered "No key in
		// prod/db/password/" about the key it had just been given.
		if _, isKey := s.Entries[folder]; isKey && folder != "" {
			empty = textclean.Record(folder) + " is a key, not a folder — " +
				req.Surface().Call("kv.show", plugin.Arg{Name: "key", Value: folder, Positional: true}) + " describes it"
		}
		return view.Tree{Roots: []view.Node{}, Empty: empty}, nil
	}
	sort.Strings(names)

	// Narrowed to a folder, the tree is rooted at it: `kv tree prod/db` drew
	// "prod/ 2 keys" above db/, a count of prod/ that left out every key of
	// prod/ outside db/, beside a `kv tree` that counts three there.
	root := &treeNode{}
	top := root
	if folder != "" {
		top = root.child(folder, true)
	}
	deepest := 1
	for _, k := range names {
		parts := strings.Split(strings.TrimPrefix(k, folderPrefix(folder)), "/")
		deepest = max(deepest, len(parts))
		cur := top
		cur.keys++
		for _, p := range parts[:len(parts)-1] {
			cur = cur.child(p, true)
			cur.keys++
		}
		leaf := cur.child(parts[len(parts)-1], false)
		leaf.key, leaf.kind = k, s.Entries[k].Kind
	}
	if folder != "" {
		deepest++
	}
	tree, shown := levels.Fit(req.AnswerBudget(), deepest, func(n int, room *levels.Room) view.Tree {
		return view.Tree{Roots: root.render(n, room)}
	})
	if shown < deepest {
		tree.Warnings = []view.Error{levels.Cut(shown, "name a folder as "+req.Surface().InputName("folder")+" to see inside it")}
	}
	return tree, nil
}

// folderPrefix is folder as the start of a key under it, "" for the whole store.
func folderPrefix(folder string) string {
	if folder == "" {
		return ""
	}
	return folder + "/"
}

// treeNode is a folder or a leaf while the tree is being built; the order
// of insertion is the sorted order of the keys, which is the order drawn.
//
// A folder and a leaf of the same label are two nodes: a key `a` beside `a/top`
// is an entry and a folder, the store holds both, and `kv.list` and the count
// say so. One node per label drew the folder alone, and the entry was on every
// page but the map.
//
// key is the whole name of the entry a leaf is, and empty on a folder, which has no page
// of its own: what a key pressed on the node opens (view.Node.Ref). keys is how many are
// in a folder, at any depth: counted as they are put there, since a tree is drawn more
// than once to fit an answer and a count at each folder walks all that is under it.
type treeNode struct {
	label    string
	folder   bool
	key      string
	kind     string
	keys     int
	children []*treeNode
}

// child is the node of label in n, made where it is not there yet. The keys come sorted,
// so all that start with one folder come together and the last child is the one to look
// at: looking at them all made a store of many keys side by side slow by their square.
func (n *treeNode) child(label string, folder bool) *treeNode {
	if last := len(n.children) - 1; last >= 0 && n.children[last].label == label && n.children[last].folder == folder {
		return n.children[last]
	}
	c := &treeNode{label: label, folder: folder}
	n.children = append(n.children, c)
	return c
}

// render draws each label as a listed name (plugin.ListedName): a key's name is
// whatever its writer typed, and cleaned of its control characters two names
// that differ drew alike, while a newline in one started a line of the map a
// reader took for another entry.
//
// down is how many levels are drawn. A folder at the last of them is closed, and
// the count beside it says what is in it as it does on an open one.
func (n *treeNode) render(down int, room *levels.Room) []view.Node {
	if down == 0 || room.Spent() {
		return nil
	}
	out := make([]view.Node, 0, len(n.children))
	for _, c := range n.children {
		node := view.Node{Label: plugin.ListedName(c.label), Detail: c.kind, Ref: c.key}
		if c.folder {
			node.Label += "/"
			node.Detail = format.CountOf(c.keys, "key")
			node.Children = c.render(down-1, room)
		}
		out = append(out, node)
	}
	room.Take(out)
	return out
}
