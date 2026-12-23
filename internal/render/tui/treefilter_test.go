package tui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// nodesShown are the nodes of the tree in section that the screen draws, each by the
// labels down to it.
func nodesShown(t *testing.T, m Model, section string) []string {
	t.Helper()
	i := slices.IndexFunc(walkedLists(m.result.raw), func(l rowCursor) bool { return l.section == section && l.tree != nil })
	if i < 0 {
		t.Fatalf("no tree in %q", section)
	}
	var out []string
	walkedLists(m.result.raw)[i].tree.eachNode(func(_ int, path []view.Node) bool {
		out = append(out, labelsOfPath(path))
		return true
	})
	return out
}

// A node is drawn where it is, so one a filter finds brings the branches it is under.
// The words are looked for in the labels down to it and in its detail, as they are in the
// whole name a list of the same things has for it: one word names the branch and one the
// node, a branch has all that is in it, and a name is typed as it is written.
func TestAFilterOfATreeLeavesTheNodesItFindsWhereTheyAre(t *testing.T) {
	db, password := "shared/ › db/", "shared/ › db/ › password"
	for text, want := range map[string][]string{
		"password":     {"shared/", db, password},
		"PASSword":     {"shared/", db, password},
		"token":        {"shared/", "shared/ › token", "own/", "own/ › token"},
		"own tok":      {"own/", "own/ › token"},
		"own/tok":      {"own/", "own/ › token"},
		"db":           {"shared/", db, password},
		"rotated days": {"shared/", db, password},
		"2 keys":       {"shared/"},
		"db token":     nil,
	} {
		m := filterRows(t, treeOn(t, secretsTree(), 80, 24), text)
		if got := nodesShown(t, m, ""); !slices.Equal(got, want) {
			t.Errorf("%q leaves %q, want %q", text, got, want)
		}
	}
	m := filterRows(t, treeOn(t, secretsTree(), 80, 24), "password")
	onScreen(t, m, "3 of 6 nodes", "shared/ 2 keys", "password rotated 2 days ago")
	if screen := plain(m.View().Content); strings.Contains(screen, "own/") || strings.Contains(screen, "token") {
		t.Errorf("the tree still draws what the filter hides:\n%s", screen)
	}
	if label, offered := offeredKey(treeOn(t, secretsTree(), 80, 24), "/"); !offered || label != "filter" {
		t.Error("the footer of a tree does not offer /")
	}
}

// The cursor is on the node it was on and the next key opens that one, not the node its
// place in the shorter tree would make it, and clearing the filter leaves it there.
func TestAKeyUnderAFilterOpensTheNodeTheCursorIsOn(t *testing.T) {
	var got callsMade
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode), keyEnd)
	m = keysOn(t, filterRows(t, m, "own"), "enter")
	onNodeOf(t, m, "", "own/", "token")
	pressRun(t, m, keyEnter)
	m = filterRows(t, keysOn(t, m, "esc", "home", "down", "down"), "tok")
	onNodeOf(t, m, "", "shared/", "token")
	m = keysOn(t, m, "down", "down")
	onNodeOf(t, m, "", "own/", "token")
	m = keysOn(t, m, "down")
	onNodeOf(t, m, "", "own/", "token")
	m = keysOn(t, m, "enter")
	pressRun(t, m, keyEnter)
	if want := (callsMade{"demo.key own/token", "demo.key own/token"}); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	m = keysOn(t, m, "esc")
	onNodeOf(t, m, "", "own/", "token")
	if shown := nodesShown(t, m, ""); len(shown) != 6 {
		t.Errorf("the filter is cleared and the tree has %q", shown)
	}
}

func TestAFilterThatFindsNoNodeSaysSoAndGivesTheNodeBack(t *testing.T) {
	var got callsMade
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode), keyDown, keyDown)
	m = filterRows(t, m, "zzz")
	onScreen(t, m, "0 of 6 nodes", `no node matches "zzz" — esc clears the filter`)
	m = keysOn(t, m, "enter")
	if _, offered := offeredKey(m, "enter"); offered {
		t.Error("a key on a node is offered with none shown")
	}
	if m = pressRun(t, m, keyEnter); len(got) != 0 || !strings.Contains(m.flashBad, "enter show acts on a highlighted node, and the filter shows none") {
		t.Errorf("enter with no node shown ran %q and said %q", got, m.flashBad)
	}
	onNodeOf(t, keysOn(t, m, "esc"), "", "shared/", "db/", "password")
}

// A tree with a branch that stops short was searched as far as it goes, and the line
// says that, as it does of a list cut at its limit.
func TestAFilterOverACutTreeSaysTheRestWasNotSearched(t *testing.T) {
	cut := secretsTree()
	cut.Roots[1].Children = append(cut.Roots[1].Children, view.Node{Label: view.CutLabel, Detail: "40 more"})
	m := filterRows(t, treeOn(t, cut, 100, 24), "password")
	onScreen(t, m, "3 of the 7 nodes returned", "the rest were not searched")
	onScreen(t, filterRows(t, treeOn(t, cut, 100, 24), "nothing"), "none of the 7 nodes returned matches")
	walked := secretsTree()
	walked.Warnings = []view.Error{{Code: "demo.denied", Message: "one folder could not be read"}}
	onScreen(t, filterRows(t, treeOn(t, walked, 100, 24), "password"), "3 of the 6 nodes returned")
}

// A copy of a filtered tree holds what is shown and says that it is not all of it, in
// the words and in the copy.
func TestCopyingAFilteredTreeSaysWhatItLeftOut(t *testing.T) {
	m := keysOn(t, filterRows(t, treeOn(t, secretsTree(), 80, 24), "password"), "enter")
	after, program, _ := copiedBy(t, m, fakeClipboard(t), "y")
	var tree struct {
		Roots    []view.Node
		Warnings []view.Error
	}
	if err := json.Unmarshal([]byte(program), &tree); err != nil {
		t.Fatalf("y copied %q (%v)", program, err)
	}
	if len(tree.Roots) != 1 || len(tree.Roots[0].Children) != 1 || strings.Contains(program, "token") {
		t.Errorf("y copied more than is shown:\n%s", program)
	}
	if len(tree.Warnings) != 1 || !strings.Contains(tree.Warnings[0].Message, "3 nodes hidden by a filter") {
		t.Errorf("the copy does not say what it leaves out: %+v", tree.Warnings)
	}
	if !strings.Contains(after.flash, "3 of 6 nodes") {
		t.Errorf("the footer says %q of the copy", after.flash)
	}
	cut := secretsTree()
	cut.Roots[1].Children = append(cut.Roots[1].Children, view.Node{Label: view.CutLabel, Detail: "40 more"})
	m = keysOn(t, filterRows(t, treeOn(t, cut, 80, 24), "password"), "enter")
	_, program, _ = copiedBy(t, m, fakeClipboard(t), "y")
	for _, said := range []string{"own/: 40 more", "3 nodes hidden by a filter"} {
		if !strings.Contains(program, said) {
			t.Errorf("the copy of a tree that stops short under what is hidden does not say %q:\n%s", said, program)
		}
	}
}

// On a page the list the cursor is in is the one filtered, a tree as well as a table.
func TestAFilterIsTheTreesTheCursorIsIn(t *testing.T) {
	page := treeOn(t, secretsPage(), 100, 50)
	m := filterRows(t, pressAll(t, page, keyDown, keyDown), "password")
	if m.filter.section != "keys" {
		t.Fatalf("/ in the tree filters %q", m.filter.section)
	}
	if got := nodesShown(t, m, "keys"); len(got) != 3 {
		t.Errorf("the tree has %q", got)
	}
	onScreen(t, m, "Keys › password")
	m = keysOn(t, m, "enter")
	onScreen(t, m, `Keys › 3 of 6 nodes`)
	if stores, _ := tableAt(m.result.raw, "stores"); len(stores.table.Rows) != 2 {
		t.Errorf("the table beside it has %d rows", len(stores.table.Rows))
	}
	m = filterRows(t, keysOn(t, m, "home"), "x")
	if m.filter.section != "stores" {
		t.Errorf("/ in the table filters %q", m.filter.section)
	}
	if got := nodesShown(t, m, "keys"); len(got) != 3 {
		t.Errorf("the table is filtered and the tree has %q", got)
	}
	narrow := sent(t, keysOn(t, m, "enter"), tea.WindowSizeMsg{Width: 30, Height: 50})
	if line := plain(narrow.filterLine()); !strings.Contains(line, "5 of 8 · 2 filters") {
		t.Errorf("on a narrow pane the filters of a table and a tree are %q", line)
	}
	folded := keysOn(t, pressAll(t, treeOn(t, secretsPage(), 100, 50), keyDown, keyDown), "z")
	onNodeOf(t, filterRows(t, folded, "password"), "keys", "shared/")
}

// A refresh is filtered as the answer before it was, the cursor on its node, and a node
// the filter no longer finds is said to have stopped matching.
func TestATreesFilterStaysThroughARefresh(t *testing.T) {
	m := pressAll(t, treeOn(t, secretsTree(), 100, 24), keyDown, keyDown)
	m = keysOn(t, filterRows(t, m, "rotated"), "enter")
	onNodeOf(t, m, "", "shared/", "db/", "password")
	again := answer(t, m, "demo.tree", view.Tree{Roots: append([]view.Node{{Label: "a new one"}}, secretsTree().Roots...)})
	if got := nodesShown(t, again, ""); len(got) != 3 {
		t.Errorf("after a refresh the tree has %q", got)
	}
	onNodeOf(t, again, "", "shared/", "db/", "password")
	fresh := secretsTree()
	fresh.Roots[0].Children[0].Children[0].Detail = "set now"
	fresh.Roots[1].Children[0].Detail = "rotated today"
	left := answer(t, m, "demo.tree", fresh)
	if bar := barOf(left); !strings.Contains(bar, "shared/db/password no longer matches the filter; this is the node now in its place") {
		t.Errorf("the bar does not say why the node went:\n%s", bar)
	}
}
