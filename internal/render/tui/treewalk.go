package tui

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A tree as the cursor walks it: its nodes one after the other as they are drawn, each
// before what is under it, which is how a drawing counts them (cli.Mark.Row).
//
// **A list with nodes in the place of rows, and not a table made of them.** The cursor,
// its band, the pager, the mouse and the folds ask a list how many places it has and
// where each is drawn, and a tree answers both (rowCursor.stops). What asks more asks
// for a cell of a column: an order, the columns to show, the input a row's action fills.
// A tree dressed as a table would have answered those with a column of labels, and S
// would have been offered on it; as it is they ask the table, and a node has none.
type walkedTree struct {
	view.Tree
	size int
}

// treeOf is t as the cursor walks it.
func treeOf(t view.Tree) *walkedTree {
	return &walkedTree{Tree: t, size: countNodes(t.Roots)}
}

// countNodes is how many nodes there are in nodes and under them.
func countNodes(nodes []view.Node) int {
	n := len(nodes)
	for _, node := range nodes {
		n += countNodes(node.Children)
	}
	return n
}

// eachNode visits the nodes of t in the order they are drawn, each with the ones it is
// under before it, from the root down, until visit says to stop. The path is good until
// visit returns.
func (t *walkedTree) eachNode(visit func(i int, path []view.Node) bool) {
	i := 0
	var walk func(nodes, under []view.Node) bool
	walk = func(nodes, under []view.Node) bool {
		for _, n := range nodes {
			path := append(under, n)
			if !visit(i, path) {
				return false
			}
			if i++; !walk(n.Children, path) {
				return false
			}
		}
		return true
	}
	walk(t.Roots, nil)
}

// path is node i of t with the ones it is under before it, and nil where t has none
// there.
func (t *walkedTree) path(i int) []view.Node {
	var found []view.Node
	t.eachNode(func(at int, path []view.Node) bool {
		if at == i {
			found = path
		}
		return at < i
	})
	return found
}

// onNode reports whether t is a node of a tree, which has no cells for what reads a row.
func (t rowCursor) onNode() bool { return t.tree != nil && !t.heading }

// ref is what the capability of the node t is on calls it (view.Node.Ref), "" where it
// calls it nothing and off any node.
func (t rowCursor) ref() string {
	if !t.onNode() {
		return ""
	}
	path := t.tree.path(t.row)
	if len(path) == 0 {
		return ""
	}
	return path[len(path)-1].Ref
}

// lineWord is what a line of a list is called where the screen speaks of one.
func lineWord(node bool) string {
	if node {
		return "node"
	}
	return "row"
}

// line is that word for the list t.
func (t rowCursor) line() string { return lineWord(t.tree != nil) }

// line is that word for the list the cursor is in.
func (m Model) line() string {
	cur, _ := m.cursorIn(m.result.raw)
	return cur.line()
}

// pathBetween parts the labels down to a node where they are said on one line.
const pathBetween = " › "

// nodeName is what tells the last node of path from the others of its tree, for the
// next answer to be asked for it: what its capability calls it (view.Node.Ref), or for
// a node with nothing to open, the labels down to it.
func nodeName(path []view.Node) (name string, byRef bool) {
	if ref := path[len(path)-1].Ref; ref != "" {
		return ref, true
	}
	return labelsOfPath(path), false
}

func labelsOfPath(path []view.Node) string {
	labels := make([]string, len(path))
	for i, n := range path {
		labels[i] = n.Label
	}
	return strings.Join(labels, pathBetween)
}

// named is the place in t of the node h was held on, the one nearest its old place where
// several are called that, and -1 for none.
func (t *walkedTree) named(h rowHold) int {
	found := -1
	t.eachNode(func(i int, path []view.Node) bool {
		is := h.byRef && path[len(path)-1].Ref == h.cell || !h.byRef && labelsOfPath(path) == h.cell
		if is && (found < 0 || abs(i-h.row) < abs(found-h.row)) {
			found = i
		}
		return true
	})
	return found
}

// matching is the nodes of t that every word of text finds, by index: in the labels down
// to the node, joined as the names they are parts of, or in its detail. The branches
// count, as they do in the whole name a list has for the same thing: `db pass` is
// db/password there and here, and `db` is db/ with all that is in it.
func (t *walkedTree) matching(text string) []int {
	words, found := strings.Fields(strings.ToLower(text)), []int{}
	t.eachNode(func(i int, path []view.Node) bool {
		var name strings.Builder
		for _, n := range path {
			label := textclean.Terminal(n.Label)
			name.WriteString(label)
			if !strings.HasSuffix(label, "/") {
				name.WriteString("/")
			}
		}
		said := []string{strings.ToLower(name.String()), strings.ToLower(textclean.Terminal(path[len(path)-1].Detail))}
		if !slices.ContainsFunc(words, func(word string) bool {
			return !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, word) })
		}) {
			found = append(found, i)
		}
		return true
	})
	return found
}

// branchesTo is t with the nodes at found, in the order they are drawn, and the ones
// those are under, and where in t each of them is.
func (t *walkedTree) branchesTo(found []int) (view.Tree, []int) {
	left, kept, at := t.Tree, []int{}, -1
	var keep func(nodes []view.Node) []view.Node
	keep = func(nodes []view.Node) []view.Node {
		var out []view.Node
		for _, n := range nodes {
			at++
			is, before := len(found) > 0 && found[0] == at, len(kept)
			if is {
				found = found[1:]
			}
			kept = append(kept, at)
			if n.Children = keep(n.Children); !is && len(n.Children) == 0 {
				kept = kept[:before]
				continue
			}
			out = append(out, n)
		}
		return out
	}
	left.Roots = keep(t.Roots)
	return left, kept
}

// stopsShort reports whether t is a part of what it is a tree of: a branch says what it
// left out (view.CutLabel), or a warning says something is missing.
func (t *walkedTree) stopsShort() bool {
	short := slices.ContainsFunc(t.Warnings, func(w view.Error) bool { return !w.Advisory })
	t.eachNode(func(_ int, path []view.Node) bool {
		last := path[len(path)-1]
		short = short || last.Label == view.CutLabel && len(last.Children) == 0
		return !short
	})
	return short
}

// record is the table and the row of it that the record of the place t is drawn and
// copied from (cli.Inspect): the row the cursor is on, and for a node a row made of what
// it holds.
//
// Label and Detail are the two its line draws, whole here where the line wraps them into
// the tree, and Under is where that is, which is off the pane as often as not. Name is
// what its capability calls it (view.Node.Ref), said nowhere on the tree and the one
// thing of it to be copied into a call. A node without one of them has no such field,
// where a row with nothing in a column says so: no list of columns promised it.
func (t rowCursor) record() (view.Table, int) {
	if !t.onNode() {
		return t.table, t.row
	}
	path := t.tree.path(t.row)
	if len(path) == 0 {
		return view.Table{}, 0
	}
	n := path[len(path)-1]
	one := view.Table{}
	var cells []view.Cell
	put := func(c view.Column, cell view.Cell) {
		if cell.Text != "" {
			one.Columns, cells = append(one.Columns, c), append(cells, cell)
		}
	}
	put(view.Column{Name: "Label", Role: view.RoleTitle}, view.Plain(n.Label))
	put(view.Column{Name: "Detail"}, view.Plain(n.Detail))
	put(view.Column{Name: "Under"}, view.Plain(labelsOfPath(path[:len(path)-1])))
	if n.Ref != "" {
		put(view.Column{Name: "Name", Kind: view.KindName}, view.Name(n.Ref))
	}
	one.Add(cells...)
	return one, 0
}

// heldName is what the notice of a node that left calls it.
func (h rowHold) heldName() string {
	if h.byRef {
		return textclean.Name(h.cell)
	}
	return h.cell
}
