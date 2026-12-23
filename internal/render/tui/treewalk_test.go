package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secretsTree is a store drawn as folders: six nodes, the three that are a key called by
// its whole name, and the folders by nothing.
func secretsTree() view.Tree {
	return view.Tree{Roots: []view.Node{
		{Label: "shared/", Detail: "2 keys", Children: []view.Node{
			{Label: "db/", Children: []view.Node{
				{Label: "password", Detail: "rotated 2 days ago", Ref: "shared/db/password"},
			}},
			{Label: "token", Ref: "shared/token"},
		}},
		{Label: "own/", Children: []view.Node{{Label: "token", Ref: "own/token"}}},
	}}
}

// secretsPage is that tree between two tables, with a second list under its key.
func secretsPage() view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "stores", Title: "Stores", View: rowsOf(2)},
		{ID: "keys", Title: "Keys", View: secretsTree()},
		{ID: "keys", Title: "Keys again", View: rowsOf(3)},
		{ID: "last", Title: "Last", View: view.Table{Columns: []view.Column{{Name: "ID"}, {Name: "Name"}, {Name: "Age"}}, Rows: [][]string{{"9", "z", "1d"}, {"8", "y", "2d"}}}},
	}}
}

// treeRegistry declares demo.tree, which answers what page returns and binds a key that
// reads a row, and demo.item, what that opens.
func treeRegistry(t *testing.T, page func() view.View) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.tree", Summary: "tree", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{{Key: "x", Label: "expire", Target: "demo.item", Source: plugin.ActionRow, Bare: true}},
			Run:     func(context.Context, plugin.Request) (view.View, error) { return page(), nil }},
		{ID: "demo.item", Summary: "item", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				return view.Text{Body: "item " + req.String("id")}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func treeOn(t *testing.T, v view.View, w, h int) Model {
	t.Helper()
	return leafOn(t, treeRegistry(t, func() view.View { return v }), "demo.tree", w, h)
}

// markedLine is the one line of the screen the cursor's marker is on, from the marker.
func markedLine(t *testing.T, m Model) string {
	t.Helper()
	var marked []string
	for _, line := range listSide(m) {
		if _, after, ok := strings.Cut(line, "▸ "); ok {
			marked = append(marked, strings.TrimRight(after, " │┃"))
		}
	}
	if len(marked) != 1 {
		t.Fatalf("%d lines carry the cursor's marker:\n%s", len(marked), plain(m.View().Content))
	}
	return marked[0]
}

// onNodeOf fails t unless the cursor is on the node of section that the labels down to
// it say, and drawn on it.
func onNodeOf(t *testing.T, m Model, section string, labels ...string) {
	t.Helper()
	cur, ok := m.cursorIn(m.result.raw)
	if !ok || !cur.onNode() {
		t.Fatalf("the cursor is on no node: %+v", cur)
	}
	if got := labelsOfPath(cur.tree.path(cur.row)); cur.section != section || got != strings.Join(labels, " › ") {
		t.Fatalf("the cursor is on %q of %q, want %q of %q", got, cur.section, labels, section)
	}
	if line := markedLine(t, m); !strings.Contains(line, labels[len(labels)-1]) {
		t.Errorf("the marker is on %q, want the line of %q", line, labels)
	}
}

func TestATreeIsWalkedANodeAtATime(t *testing.T) {
	m := treeOn(t, secretsTree(), 80, 24)
	onNodeOf(t, m, "", "shared/")
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "6 nodes") || !strings.Contains(meta, "node 1/6") {
		t.Errorf("the line above a tree says %q, want its nodes and the one the cursor is on", meta)
	}
	for _, labels := range [][]string{{"shared/", "db/"}, {"shared/", "db/", "password"}, {"shared/", "token"}, {"own/"}, {"own/", "token"}} {
		m = pressAll(t, m, keyDown)
		onNodeOf(t, m, "", labels...)
	}
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "node 6/6") {
		t.Errorf("the line above a tree says %q on its last node", meta)
	}
	onNodeOf(t, pressAll(t, m, keyDown), "", "own/", "token")
	onNodeOf(t, pressAll(t, m, keyUp), "", "own/")
	onNodeOf(t, pressAll(t, m, keyHome), "", "shared/")
	onNodeOf(t, pressAll(t, m, keyHome, keyEnd), "", "own/", "token")
	if labels := footerLabels(m); labels["node"] == 0 || labels["row"] != 0 {
		t.Errorf("the footer of a tree calls what the arrows walk %v", labels)
	}
}

// The band is on the node the cursor is on, over every line of it, and a tree the
// screen draws with no cursor in it has room for none.
func TestTheNodeUnderTheCursorIsDrawnInTheBand(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown)
	banded := 0
	for _, line := range strings.Split(m.viewport.View(), "\n") {
		if strings.Contains(line, "48;") {
			banded++
			if !strings.Contains(ansi.Strip(line), "password rotated 2 days ago") {
				t.Errorf("the band is on %q", ansi.Strip(line))
			}
		}
	}
	if banded != 1 {
		t.Errorf("%d lines are in the band, want the node's one", banded)
	}
}

// A page is walked through its tables and its trees in the order they are on it, each
// key naming the first list of it whatever that is.
func TestAPageWithATreeBesideItsTablesIsWalkedThroughAll(t *testing.T) {
	m := treeOn(t, secretsPage(), 100, 50)
	if keys := sectionKeys(m.result.stopsIn(m.result.raw)); !slices.Equal(keys, []string{"stores", "keys", "last"}) {
		t.Fatalf("walked %v, want the first list of each key", keys)
	}
	standsOn(t, m, "stores", 0, "1")
	m = pressAll(t, m, keyDown, keyDown)
	onNodeOf(t, m, "keys", "shared/")
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "Keys 1/6") {
		t.Errorf("the line above the page says %q, want the tree and the node in it", meta)
	}
	m = pressAll(t, m, keyDown, keyDown, keyDown, keyDown, keyDown)
	onNodeOf(t, m, "keys", "own/", "token")
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "last", 0, "9")
	onNodeOf(t, pressAll(t, m, keyUp), "keys", "own/", "token")
}

// A page of one tree beside facts counts the node as a node, where a page of one table
// counts a row.
func TestAPageOfOneTreeCountsItsNodes(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "facts", Title: "Facts", View: view.KeyValue{Pairs: []view.Pair{{Key: "keys", Value: "3"}}}},
		{ID: "keys", Title: "Keys", View: secretsTree()},
	}}
	m := pressAll(t, treeOn(t, page, 100, 40), keyDown)
	onNodeOf(t, m, "keys", "shared/", "db/")
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "node 2/6") {
		t.Errorf("the line above the page says %q, want node 2/6", meta)
	}
}

// An empty tree is a sentence, and there is nowhere in it to stand.
func TestAnEmptyTreeHasNoCursor(t *testing.T) {
	m := treeOn(t, view.Tree{Empty: "no keys yet"}, 80, 24)
	if screen := plain(m.View().Content); m.walked() || strings.Contains(screen, "▸") || strings.Contains(screen, "node") {
		t.Errorf("an empty tree is walked:\n%s", screen)
	}
}

func TestAClickPutsTheCursorOnTheNodeItIsOn(t *testing.T) {
	m := treeOn(t, secretsTree(), 80, 24)
	m = clickAt(t, m, 12, lineWith(t, m, 0, "own/"))
	onNodeOf(t, m, "", "own/")
	m = clickAt(t, m, 12, lineWith(t, m, 0, "password"))
	onNodeOf(t, m, "", "shared/", "db/", "password")
	if m.inspecting() {
		t.Error("the first click on a node opened its record")
	}
	if m = clickAt(t, m, 12, lineWith(t, m, 0, "password")); !m.inspecting() {
		t.Error("a click on the node under the cursor did not open its record")
	}
}

// longTree is a tree of folders of ten keys each, every third with a detail that wraps
// on a pane of eighty columns.
func longTree(folders int) view.Tree {
	var t view.Tree
	for i := range folders {
		n := view.Node{Label: fmt.Sprintf("folder-%02d/", i)}
		for j := range 10 {
			key := view.Node{Label: fmt.Sprintf("key-%02d-%d", i, j), Ref: fmt.Sprintf("folder-%02d/key-%02d-%d", i, i, j)}
			if j%3 == 0 {
				key.Detail = strings.Repeat("said at some length ", 6)
			}
			n.Children = append(n.Children, key)
		}
		t.Roots = append(t.Roots, n)
	}
	return t
}

// The pane follows the cursor over every node whole, those of several lines included,
// and the pager takes the cursor with it.
func TestThePaneKeepsTheNodeUnderTheCursorWhole(t *testing.T) {
	m := treeOn(t, longTree(8), 80, 20)
	last := m.lastWalkedRow(m.result.raw)
	if last != 87 {
		t.Fatalf("the last node is %d, want 87", last)
	}
	shown := func(when string) {
		t.Helper()
		span, found := m.rowSpan(m.resultOptions())
		top := m.viewport.YOffset()
		if !found || span.first < top || span.last >= top+m.viewport.Height() {
			t.Fatalf("%s node %d is on lines %+v, and the pane shows %d to %d", when, m.row, span, top, top+m.viewport.Height()-1)
		}
	}
	for range last {
		m = pressAll(t, m, keyDown)
		shown("walking down,")
	}
	if m.row != last {
		t.Fatalf("walked down to node %d", m.row)
	}
	for range last {
		m = pressAll(t, m, keyUp)
		shown("walking up,")
	}
	pages := 0
	for m.row < last && pages < 40 {
		m = keysOn(t, m, "pgdown")
		shown("paging down,")
		pages++
	}
	if m.row != last || pages < 5 {
		t.Errorf("%d pages down stand on node %d, want the last, %d", pages, m.row, last)
	}
	rolled := treeOn(t, longTree(8), 80, 20)
	for range 6 {
		rolled = quietly(t, rolled, tea.MouseWheelMsg{X: 10, Y: 8, Button: tea.MouseWheelDown})
	}
	if rolled.row == 0 || rolled.viewport.YOffset() == 0 {
		t.Errorf("the wheel left the cursor on node %d and the pane at %d", rolled.row, rolled.viewport.YOffset())
	}
}

// A refresh finds the node by what its capability calls it, wherever it is drawn now,
// and a folder, which nothing opens, by the labels down to it.
func TestARefreshKeepsTheCursorOnItsNode(t *testing.T) {
	moved := view.Tree{Roots: []view.Node{
		{Label: "a new one", Ref: "new"},
		{Label: "own/", Children: []view.Node{{Label: "token", Ref: "own/token"}, {Label: "db/"}}},
		{Label: "shared/", Children: []view.Node{
			{Label: "token (shared)", Ref: "shared/token"},
			{Label: "db/", Detail: "1 key", Children: []view.Node{{Label: "password", Ref: "shared/db/password"}}},
		}},
	}}
	m := pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown, keyDown)
	onNodeOf(t, m, "", "shared/", "token")
	onNodeOf(t, answer(t, m, "demo.tree", moved), "", "shared/", "token (shared)")

	m = pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown)
	onNodeOf(t, m, "", "shared/", "db/")
	m = answer(t, m, "demo.tree", moved)
	onNodeOf(t, m, "", "shared/", "db/")
	if bar := barOf(m); strings.Contains(bar, "left the list") {
		t.Errorf("a node that is still there is said to have left:\n%s", bar)
	}

	alike := view.Tree{Roots: []view.Node{{Label: "backup"}, {Label: "backup"}, {Label: "backup"}}}
	m = answer(t, pressAll(t, treeOn(t, alike, 80, 24), keyDown), "demo.tree", alike)
	if m.row != 1 {
		t.Errorf("a refresh of three nodes called the same moves the cursor from the second to place %d", m.row+1)
	}
}

// Two nodes of one label, in two folders, are told apart, and a node that went is said
// to have, under the name its capability has for it.
func TestANodeThatLeftIsSaidByItsName(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 100, 24), keyDown, keyDown, keyDown)
	onNodeOf(t, m, "", "shared/", "token")
	gone := secretsTree()
	gone.Roots[0].Children = gone.Roots[0].Children[:1]
	m = answer(t, m, "demo.tree", gone)
	onNodeOf(t, m, "", "own/")
	if bar := barOf(m); !strings.Contains(bar, "shared/token left the list on refresh; this is the node now in its place") {
		t.Errorf("the bar does not say which node left:\n%s", bar)
	}

	odd := view.Tree{Roots: []view.Node{{Label: "a"}, {Label: "token", Ref: "token "}}}
	m = answer(t, pressAll(t, treeOn(t, odd, 100, 24), keyDown), "demo.tree", view.Tree{Roots: odd.Roots[:1]})
	if bar := barOf(m); !strings.Contains(bar, `"token " left the list`) {
		t.Errorf("a name that ends in a space is not said as it is:\n%s", bar)
	}
}

// A page that answers a table where it answered a tree has no node for the cursor to be
// held on, which is not the node having left.
func TestATableInThePlaceOfATreeIsEnteredWhereTheTreeWas(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown)
	m = answer(t, m, "demo.tree", rowsOf(3))
	standsOn(t, m, "", 0, "3")
	if bar := barOf(m); strings.Contains(bar, "left the list") {
		t.Errorf("a tree that became a table is said to have lost a node:\n%s", bar)
	}
}

// What arranges a table's cells is nothing to do with a tree: an order, the columns to
// show and the wrapping of values are not offered on one and do nothing there. On a page
// that has a table too, they are the table's, from the table.
func TestATreeOffersNothingThatArrangesCells(t *testing.T) {
	m := treeOn(t, secretsTree(), 80, 24)
	for _, k := range []string{"S", "C", "W"} {
		if label, offered := offeredKey(m, k); offered {
			t.Errorf("a tree offers %s %s", k, label)
		}
		if after := keysOn(t, m, k); after.mode != modeResult {
			t.Errorf("%s on a tree opened %v", k, after.mode)
		}
	}
	page := treeOn(t, secretsPage(), 100, 50)
	inTree := pressAll(t, page, keyDown, keyDown)
	onNodeOf(t, inTree, "keys", "shared/")
	inTable := pressAll(t, page, keyEnd)
	standsOn(t, inTable, "last", 0, "8")
	for _, k := range []string{"S", "C"} {
		if label, offered := offeredKey(inTree, k); offered {
			t.Errorf("%s %s is offered from a tree on a page", k, label)
		}
		if after := keysOn(t, inTree, k); after.mode != modeResult {
			t.Errorf("%s from a tree on a page opened %v", k, after.mode)
		}
		if _, offered := offeredKey(inTable, k); !offered {
			t.Errorf("%s is not offered on the table beside a tree", k)
		}
	}
}

// offeredKey is the word the footer has for key, and whether it offers it.
func offeredKey(m Model, key string) (string, bool) {
	for _, it := range m.resultFooterItems() {
		if slices.Contains(it.keys, key) {
			return it.label, true
		}
	}
	return "", false
}

// The record of a node is what it holds, whole: its label, its detail, where it is and
// what its capability calls it. A folder has no name to show, and says nothing of one.
func TestTheRecordOfANodeIsWhatItHolds(t *testing.T) {
	m := keysOn(t, pressAll(t, treeOn(t, secretsTree(), 160, 24), keyDown, keyDown), "space")
	recordOnScreen(t, m, inspectSplit, false)
	pane := flowed(paneOf(t, m))
	for _, want := range []string{"password", "rotated 2 days ago", "shared/ › db/", "shared/db/password"} {
		if !strings.Contains(pane, want) {
			t.Errorf("the record of a key does not say %q:\n%s", want, paneOf(t, m))
		}
	}
	folder := flowed(paneOf(t, pressAll(t, m, keyUp)))
	if !strings.Contains(folder, "db/") || strings.Contains(folder, "name") || strings.Contains(folder, "detail") {
		t.Errorf("the record of a folder says:\n%s", folder)
	}
	narrow := keysOn(t, pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown), "enter")
	recordOnScreen(t, narrow, inspectSheet, true)
	if screen := plain(narrow.View().Content); !strings.Contains(screen, "3/6") {
		t.Errorf("the record over a tree does not say which node of it this is:\n%s", screen)
	}
	onNodeOf(t, keysOn(t, narrow, "right", "esc"), "", "shared/", "token")
}

// A name is copied from the record as the capability has it, where the record quotes one
// that does not read as itself.
func TestTheNameOfANodeIsCopiedAsItIs(t *testing.T) {
	name := "shared/sp ace "
	tree := view.Tree{Roots: []view.Node{{Label: `"sp ace "`, Ref: name}}}
	m := keysOn(t, treeOn(t, tree, 160, 24), "space", "tab")
	if _, program, _ := copiedBy(t, onField(t, m, "name"), fakeClipboard(t), "c"); program != name {
		t.Errorf("c copied %q, want %q", program, name)
	}
}

// y copies the answer as it is read by a program, whichever node the cursor is on, and
// what a node is called is not in it.
func TestYOnATreeCopiesTheWholeOfIt(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown)
	_, program, _ := copiedBy(t, m, fakeClipboard(t), "y")
	var tree struct{ Roots []view.Node }
	if err := json.Unmarshal([]byte(program), &tree); err != nil || len(tree.Roots) != 2 {
		t.Fatalf("y copied %q (%v)", program, err)
	}
	if strings.Contains(program, "shared/db/password") {
		t.Errorf("the copy of a tree says what its nodes are called:\n%s", program)
	}
}

// A key that reads a row acts on none from a tree: it is not offered on a node, and
// pressed there it says where it acts.
func TestARowsKeyIsNotANodes(t *testing.T) {
	alone := treeOn(t, secretsTree(), 100, 24)
	if _, offered := offeredKey(alone, "x"); offered {
		t.Error("a key that reads a row is offered on a node")
	}
	if bar := barOf(keysOn(t, alone, "x")); !strings.Contains(bar, "x expire acts on a row of a list this page does not hold") {
		t.Errorf("a row's key on a tree says:\n%s", bar)
	}
	page := secretsPage()
	page.Items = page.Items[:2]
	m := treeOn(t, page, 100, 50)
	if _, offered := offeredKey(m, "x"); !offered {
		t.Error("the key of a page's one table is not offered on its rows, with a tree beside it")
	}
	m = pressAll(t, m, keyDown, keyDown)
	onNodeOf(t, m, "keys", "shared/")
	if _, offered := offeredKey(m, "x"); offered {
		t.Error("the key of the table is offered in the tree beside it")
	}
	if bar := barOf(keysOn(t, m, "x")); !strings.Contains(bar, "x expire acts on a row of Stores; the cursor is in Keys") {
		t.Errorf("the table's key in the tree says:\n%s", bar)
	}
}

// A tree folds as any section does, its heading saying how long it is, and opened again
// has the cursor on the node it was on.
func TestATreeFoldsAndOpensOnTheNodeItWasFoldedFrom(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsPage(), 100, 50), keyDown, keyDown, keyDown, keyDown)
	onNodeOf(t, m, "keys", "shared/", "db/", "password")
	m = keysOn(t, m, "z")
	if cur, on := m.onHeading(); !on || cur.section != "keys" {
		t.Fatalf("z left the cursor on %+v, want the tree's heading", cur)
	}
	holds(t, m, "folded", "6 nodes")
	holdsNone(t, m, "folded", "password")
	onNodeOf(t, keysOn(t, m, "enter"), "keys", "shared/", "db/", "password")
}

// The command list names the node it would act on.
func TestTheCommandListNamesTheNode(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 80, 24), keyDown, keyDown)
	if got := m.commandsSubject(); got != "node 3 · password" {
		t.Errorf("the command list is about %q", got)
	}
}
