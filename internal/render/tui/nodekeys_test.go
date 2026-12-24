package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// callsMade are the calls the keys of a test made, each its capability and the values of
// its inputs that are given.
type callsMade []string

func (o *callsMade) run(id string, inputs ...string) plugin.Handler {
	return func(_ context.Context, req plugin.Request) (view.View, error) {
		call := []string{id}
		for _, in := range inputs {
			if s := req.String(in); s != "" {
				call = append(call, s)
			}
		}
		*o = append(*o, strings.Join(call, " "))
		return view.Text{Body: strings.Join(call, " ")}, nil
	}
}

// storeRegistry declares demo.store, which answers what page returns and binds actions,
// and what those open: demo.key and demo.pin by a name, demo.port by a number.
func storeRegistry(t *testing.T, page func() view.View, got *callsMade, actions ...plugin.Action) *registry.Registry {
	t.Helper()
	reg := registry.New()
	name := plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "the key"}
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.store", Summary: "store", Safety: plugin.Read, Idempotent: true, Actions: actions,
			Run: func(context.Context, plugin.Request) (view.View, error) { return page(), nil }},
		{ID: "demo.key", Summary: "key", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{name, {Name: "note", Type: plugin.String, Help: "n"}}, Run: got.run("demo.key", "name", "note")},
		{ID: "demo.pin", Summary: "pin", Safety: plugin.Write, Idempotent: true,
			Inputs: []plugin.Field{name, {Name: "note", Type: plugin.String, Help: "n"}}, Run: got.run("demo.pin", "name", "note")},
		{ID: "demo.host", Summary: "host", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{name}, Run: got.run("demo.host", "name")},
		{ID: "demo.port", Summary: "port", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "port", Type: plugin.Int, Positional: true, Required: true, Help: "p"}}, Run: got.run("demo.port", "port")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func storeOn(t *testing.T, v view.View, got *callsMade, actions ...plugin.Action) Model {
	t.Helper()
	return leafOn(t, storeRegistry(t, func() view.View { return v }, got, actions...), "demo.store", 100, 40)
}

// showNode opens a key's page from its node, and showIn does from a node of a section.
var showNode = plugin.Action{Key: "enter", Label: "show", Target: "demo.key", Source: plugin.ActionNode, Bare: true}

func showIn(section string) plugin.Action {
	a := showNode
	a.Section = section
	return a
}

func TestAKeyOnANodeOpensWhatTheNodeIs(t *testing.T) {
	var got callsMade
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode), keyDown, keyDown)
	onNodeOf(t, m, "", "shared/", "db/", "password")
	if label, offered := offeredKey(m, "enter"); !offered || label != "show" {
		t.Errorf("the footer has %q for enter on a node with a name", label)
	}
	if after := pressRun(t, m, keyEnter); after.current.ID != "demo.key" {
		t.Errorf("enter opened %s", after.current.ID)
	}
	if !slices.Equal(got, callsMade{"demo.key shared/db/password"}) {
		t.Errorf("enter on a node ran %q, want its page under its whole name", got)
	}
}

// A folder is drawn with what is in it and called nothing, so there is no page for a key
// on it: enter opens its record as it does on a list with no page for its rows, and a
// key of the plugin's own says that it has nothing here.
func TestAKeyIsNotOfferedOnANodeWithNoName(t *testing.T) {
	var got callsMade
	pin := plugin.Action{Key: "p", Label: "pin", Target: "demo.key", Source: plugin.ActionNode, Bare: true}
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode, pin), keyDown)
	onNodeOf(t, m, "", "shared/", "db/")
	if label, _ := offeredKey(m, "enter"); label == "show" {
		t.Error("the page of a key is offered on a folder")
	}
	if _, offered := offeredKey(m, "p"); offered {
		t.Error("p is offered on a folder")
	}
	if after := pressRun(t, m, keyEnter); !after.inspecting() || after.current.ID != "demo.store" {
		t.Errorf("enter on a folder left %s with its record shown %v, want its record", after.current.ID, after.inspecting())
	}
	after := pressRun(t, m, tea.KeyPressMsg{Code: 'p', Text: "p"})
	if len(got) != 0 || !strings.Contains(after.flashBad, "db/ has nothing for p pin to act on") {
		t.Errorf("p on a folder ran %q and said %q", got, after.flashBad)
	}
	if _, offered := offeredKey(pressAll(t, m, keyDown), "p"); !offered {
		t.Error("p is not offered on the key under the folder")
	}
}

// A key that is not bare opens the form of what it leaves to ask, as a row's does, on
// the node's name.
func TestAKeyOnANodeAsksForWhatTheNodeDoesNotSay(t *testing.T) {
	var got callsMade
	pin := plugin.Action{Key: "p", Label: "pin", Target: "demo.pin", Source: plugin.ActionNode}
	m := pressAll(t, storeOn(t, secretsTree(), &got, pin), keyEnd)
	m = pressRun(t, m, tea.KeyPressMsg{Code: 'p', Text: "p"})
	if m.mode != modeForm || len(got) != 0 {
		t.Fatalf("p left mode %v and ran %q, want the form", m.mode, got)
	}
	if asked := askedNames(m.form); !slices.Equal(asked, []string{"note"}) {
		t.Errorf("the form asks %q, want the one input the node does not hold", asked)
	}
	if screen := plain(m.View().Content); !strings.Contains(screen, "demo.pin ✎  pin: own/token ─") {
		t.Errorf("the form does not say which key it is for:\n%s", screen)
	}
}

// A name that does not read as itself is quoted in the head of a form, as it is in the
// record: whoever gave the key its name would otherwise choose what the form is about.
func TestAFormQuotesANameThatDoesNotReadAsItself(t *testing.T) {
	var got callsMade
	pin := plugin.Action{Key: "p", Label: "pin", Target: "demo.pin", Source: plugin.ActionNode}
	tree := view.Tree{Roots: []view.Node{{Label: "token", Ref: "token\nshared/token"}}}
	m := pressRun(t, storeOn(t, tree, &got, pin), tea.KeyPressMsg{Code: 'p', Text: "p"})
	if screen := plain(m.View().Content); !strings.Contains(screen, `pin: "token\nshared/token" ─`) {
		t.Errorf("the form does not say the whole of the name:\n%s", screen)
	}
}

// A name the target cannot take is said, and nothing is opened on another.
func TestANameThatIsNoneForTheTargetOpensNothing(t *testing.T) {
	var got callsMade
	port := plugin.Action{Key: "p", Label: "probe", Target: "demo.port", Source: plugin.ActionNode, Bare: true}
	m := pressAll(t, storeOn(t, secretsTree(), &got, port), keyEnd)
	m = pressRun(t, m, tea.KeyPressMsg{Code: 'p', Text: "p"})
	if len(got) != 0 || !strings.Contains(m.flashBad, "this node has no port to probe") {
		t.Errorf("p ran %q and said %q", got, m.flashBad)
	}
}

// Each key of a page acts on the lists it is bound on: enter opens a row's page in the
// table and a node's in the tree, and a key of one pressed in the other says where it is.
func TestTheKeysOfATreeAndOfATableOnOnePageAreEachItsOwn(t *testing.T) {
	var got callsMade
	host := plugin.Action{Key: "enter", Label: "host", Target: "demo.host", Source: plugin.ActionRow, Bare: true, Section: "stores"}
	drop := plugin.Action{Key: "d", Label: "drop", Target: "demo.key", Source: plugin.ActionNode, Bare: true}
	page := secretsPage()
	page.Items = page.Items[:2]
	m := storeOn(t, page, &got, host, showIn("keys"), drop)
	standsOn(t, m, "stores", 0, "1")
	if label, _ := offeredKey(m, "enter"); label != "host" {
		t.Errorf("in the table enter is %q", label)
	}
	if after := pressRun(t, m, tea.KeyPressMsg{Code: 'd', Text: "d"}); !strings.Contains(after.flashBad, "d drop acts on a node of Keys; the cursor is in Stores") {
		t.Errorf("the tree's key in the table said %q", after.flashBad)
	}
	pressRun(t, m, keyEnter)
	m = pressAll(t, m, keyDown, keyDown, keyDown, keyDown)
	onNodeOf(t, m, "keys", "shared/", "db/", "password")
	if label, _ := offeredKey(m, "enter"); label != "show" {
		t.Errorf("in the tree enter is %q", label)
	}
	pressRun(t, m, keyEnter)
	pressRun(t, m, tea.KeyPressMsg{Code: 'd', Text: "d"})
	if want := (callsMade{"demo.host x", "demo.key shared/db/password", "demo.key shared/db/password"}); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// A key bound on a node and on no section reads a page's only tree. On a page of several
// it reads none, since which one is a guess.
func TestAKeyThatNamesNoSectionIsOfAPagesOnlyTree(t *testing.T) {
	var got callsMade
	two := view.Sections{Items: []view.Section{
		{ID: "one", Title: "One", View: secretsTree()},
		{ID: "two", Title: "Two", View: view.Sections{Items: []view.Section{{ID: "in", Title: "In", View: secretsTree()}}}},
	}}
	m := pressAll(t, storeOn(t, two, &got, showNode), keyDown, keyDown)
	onNodeOf(t, m, "one", "shared/", "db/", "password")
	if label, _ := offeredKey(m, "enter"); label == "show" {
		t.Error("a key that names no section is offered on a page of two trees")
	}
	pin := plugin.Action{Key: "p", Label: "pin", Target: "demo.key", Source: plugin.ActionNode, Bare: true}
	m = pressAll(t, storeOn(t, two, &got, pin), keyDown, keyDown)
	m = pressRun(t, m, tea.KeyPressMsg{Code: 'p', Text: "p"})
	if len(got) != 0 || !strings.Contains(m.flashBad, "p pin acts on a node of a page's only tree, and this page holds several") {
		t.Errorf("p ran %q and said %q", got, m.flashBad)
	}
}

// Bound both ways, plain and on a section, a key is answered by one binding: the
// section's in its tree, and the plain one where the tree is the whole answer.
func TestAKeyBoundBothWaysIsAnsweredByTheTreesOwnBinding(t *testing.T) {
	var got callsMade
	plain := plugin.Action{Key: "enter", Label: "host", Target: "demo.host", Source: plugin.ActionNode, Bare: true}
	page := view.Sections{Items: []view.Section{{ID: "keys", Title: "Keys", View: secretsTree()}}}
	pressRun(t, pressAll(t, storeOn(t, page, &got, plain, showIn("keys")), keyEnd), keyEnter)
	pressRun(t, pressAll(t, storeOn(t, secretsTree(), &got, plain, showIn("keys")), keyEnd), keyEnter)
	if want := (callsMade{"demo.key own/token", "demo.host own/token"}); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// Where there is no node to act on, a key says so, and what would give it one.
func TestAKeyOnANodeSaysWhyThereIsNone(t *testing.T) {
	pin := plugin.Action{Key: "p", Label: "pin", Target: "demo.key", Source: plugin.ActionNode, Bare: true}
	inKeys := pin
	inKeys.Section = "keys"
	press := tea.KeyPressMsg{Code: 'p', Text: "p"}
	for name, c := range map[string]struct {
		page   view.View
		action plugin.Action
		before []string
		want   string
	}{
		"an empty tree": {view.Tree{Empty: "no keys"}, pin, nil,
			"p pin acts on a highlighted node of a tree, and this page has none"},
		"an empty tree in its section": {view.Sections{Items: []view.Section{{ID: "keys", Title: "Keys", View: view.Tree{Empty: "no keys"}}}}, inKeys, nil,
			"p pin acts on a node of Keys, which has none"},
		"a table": {rowsOf(2), pin, nil, "p pin acts on a node of a tree this page does not hold"},
		"its section folded": {secretsPage(), inKeys, []string{"down", "down", "z"},
			"p pin acts on a highlighted node, and the cursor is on the heading of Keys — enter unfolds it"},
	} {
		t.Run(name, func(t *testing.T) {
			var got callsMade
			m := pressRun(t, keysOn(t, storeOn(t, c.page, &got, c.action), c.before...), press)
			if len(got) != 0 || !strings.Contains(m.flashBad, c.want) {
				t.Errorf("p ran %q and said %q, want %q", got, m.flashBad, c.want)
			}
		})
	}
}

// A node scrolled off the pane is brought back by the first press, and the next acts on
// it: what a key opens is something a person can read the line of.
func TestAKeyBringsItsNodeBackBeforeItActs(t *testing.T) {
	var got callsMade
	notes := view.Text{Body: strings.Repeat("a line\n", 200)}
	page := view.Sections{Items: []view.Section{{ID: "keys", Title: "Keys", View: secretsTree()}, {ID: "notes", Title: "Notes", View: notes}}}
	m := keysOn(t, storeOn(t, page, &got, showNode), "end", "pgdown", "pgdown", "pgdown", "pgdown")
	if m.rowShown() {
		t.Fatal("the fixture's cursor is still on the pane")
	}
	m = pressRun(t, m, keyEnter)
	if len(got) != 0 || !m.rowShown() || !strings.Contains(m.flash, "enter show acts on the highlighted node, back on screen now — press enter again") {
		t.Fatalf("the first enter ran %q, brought the node back %v and said %q", got, m.rowShown(), m.flash)
	}
	if pressRun(t, m, keyEnter); !slices.Equal(got, callsMade{"demo.key own/token"}) {
		t.Errorf("the second enter ran %q", got)
	}
}

// esc from the page of a node is back on its node.
func TestEscFromANodesPageIsBackOnTheNode(t *testing.T) {
	var got callsMade
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode), keyDown, keyDown, keyDown)
	m = runLanded(t, press(t, m, "enter"))
	if m.current.ID != "demo.key" {
		t.Fatalf("enter opened %s", m.current.ID)
	}
	if m = press(t, m, "esc"); m.mode == modeRunning {
		m = runLanded(t, m)
	}
	onNodeOf(t, m, "", "shared/", "token")
}

// A tree whose nodes open in the capability that draws it is walked down a folder at a
// time, each beneath the one it was opened from, and esc comes back up the same way.
func TestATreeOfFoldersIsOpenedAndLeftAFolderAtATime(t *testing.T) {
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{{
		ID: "demo.dir", Summary: "folder", Safety: plugin.Read, Idempotent: true,
		Inputs:  []plugin.Field{{Name: "path", Type: plugin.Path, Positional: true, Default: ".", Help: "p"}},
		Actions: []plugin.Action{{Key: "enter", Label: "open", Target: "demo.dir", Source: plugin.ActionNode, Under: "path", Bare: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Tree{Roots: []view.Node{{Label: "in " + req.String("path"), Ref: "."}, {Label: "sub/", Ref: "sub"}}}, nil
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	m := listingOf(t, reg, "demo.dir", nil, nil)
	for _, folder := range []string{"./sub", "./sub/sub"} {
		next, cmd := pressAll(t, m, keyDown).Update(keyEnter)
		m = ranHere(t, next.(Model), cmd)
		if line := markedLine(t, m); line != "in "+folder {
			t.Fatalf("enter opened %q, want the folder %s", line, folder)
		}
	}
	for _, folder := range []string{"./sub", "."} {
		next, cmd := m.Update(keyEsc)
		m = ranHere(t, next.(Model), cmd)
		onNodeOf(t, m, "", "sub/")
		if screen := plain(m.View().Content); !strings.Contains(screen, "in "+folder+" ") {
			t.Fatalf("esc is not back in %s:\n%s", folder, screen)
		}
	}
}

// The command list says that a key acts on the node, where a table's says the row.
func TestTheCommandListSaysAKeyActsOnTheNode(t *testing.T) {
	var got callsMade
	m := pressAll(t, storeOn(t, secretsTree(), &got, showNode), keyEnd).openCommands("")
	if screen := plain(m.View().Content); !strings.Contains(screen, "→ demo.key, this node") {
		t.Errorf("the command list does not say what enter acts on:\n%s", screen)
	}
}

// A tile has no node, so its key opens the page that has one: the tile's own shape where
// the tile drew the tree, and not where it drew a table under the tree's name.
func TestANodesKeyOnATileOpensThePageHoldingTheTree(t *testing.T) {
	onKeys := capAction{key: "x", label: "drop", src: srcNode, section: "keys"}
	table := view.Sections{Items: []view.Section{{ID: "keys", Title: "Keys", View: rowsOf(2)}}}
	for name, c := range map[string]struct {
		drew   view.View
		detail bool
	}{
		"the page holding the tree":  {secretsPage(), false},
		"a table under the tree's":   {table, true},
		"facts, the tree on another": {view.KeyValue{Pairs: []view.Pair{{Key: "keys", Value: "3"}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			m := sectioned(t, listed("alpha", ""), 120, 40)
			m.selected = 1
			tl := &m.tiles[1]
			tl.cap.Detailed, tl.view, tl.actions = true, c.drew, []capAction{onKeys}
			got := press(t, m, "x")
			if got.current.ID != "alpha.status" || got.lastValues["detail"] != c.detail {
				t.Errorf("x opened %q with %v, want detail %v", got.current.ID, got.lastValues, c.detail)
			}
			if !strings.Contains(got.flash, "pick a node, then x drop") {
				t.Errorf("the tile's key says %q", got.flash)
			}
		})
	}
}
