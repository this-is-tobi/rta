package plugin

import (
	"strings"
	"testing"
)

// browsing is a plugin whose listing and whose tree both name things by a path
// beneath the folder they were read from, and whose page opens one of them.
func browsing() Plugin {
	return Plugin{
		Name:    "demo",
		Summary: "demo plugin",
		Capabilities: []Capability{
			{ID: "demo.file.tree", Summary: "the files under a folder", Safety: Read, Run: noop,
				Inputs: []Field{
					{Name: "root", Type: Path, Help: "the folder", Positional: true, Default: "."},
					{Name: "elsewhere", Type: Path, Help: "a folder nobody has to give"},
					{Name: "prefix", Type: String, Help: "names that start so", Default: "a"},
				},
				Actions: []Action{
					{Key: "enter", Label: "open", Target: "demo.file.show", Source: ActionNode, Under: "root"},
					{Key: "x", Label: "remove", Target: "demo.file.rm", Source: ActionNode},
					{Key: "a", Label: "add", Target: "demo.file.add"},
				}},
			{ID: "demo.file.list", Summary: "the files in a folder", Safety: Read, Run: noop,
				Inputs: []Field{{Name: "root", Type: Path, Help: "the folder", Positional: true, Required: true}},
				Actions: []Action{
					{Key: "enter", Label: "open", Target: "demo.file.show", Source: ActionRow, Under: "root", Bare: true},
				}},
			{ID: "demo.file.show", Summary: "one file", Safety: Read, Run: noop,
				Inputs: []Field{{Name: "file", Type: Path, Help: "the file", Required: true, Positional: true}}},
			{ID: "demo.file.rm", Summary: "remove a file", Safety: Destructive, Run: noop,
				Inputs: []Field{{Name: "name", Type: String, Help: "the file", Required: true, Positional: true}}},
			{ID: "demo.file.add", Summary: "add a file", Safety: Write, Run: noop,
				Inputs: []Field{{Name: "title", Type: String, Help: "its name"}}},
		},
	}
}

// A key on a node is admitted as a key on a row is, and what only a node changes is
// asked here: it has one name and no columns, so the target needs a place for a name
// and nothing else can be read off it.
func TestAKeyOnANodeIsAdmittedAsAKeyOnARowIs(t *testing.T) {
	if err := browsing().Validate(); err != nil {
		t.Fatalf("a tree whose nodes open a page was refused: %v", err)
	}
	tree := func(p *Plugin) *Capability { return &p.Capabilities[0] }

	// A page holding a tree beside a list opens another record from each, and a
	// tree shown bare and on a page answers one verb on both.
	sectioned := browsing()
	tree(&sectioned).Actions = append(tree(&sectioned).Actions,
		Action{Key: "enter", Label: "open", Target: "demo.file.show", Source: ActionRow, Section: "recent"},
		Action{Key: "x", Label: "remove", Target: "demo.file.rm", Source: ActionNode, Section: "files"})
	if err := sectioned.Validate(); err != nil {
		t.Fatalf("a key bound on a tree and on a section was refused: %v", err)
	}
	across := browsing()
	tree(&across).Actions[2] = Action{Key: "K", Label: "lock", Target: "lock.add", Source: ActionNode}
	if err := across.Validate(); err != nil {
		t.Fatalf("a key on a node that opens another plugin's form was refused: %v", err)
	}

	for _, tc := range []struct {
		name    string
		mutate  func(*Plugin)
		wantSub string
	}{
		{"a target with no place for a name", func(p *Plugin) { tree(p).Actions[1].Target = "demo.file.add" },
			`"demo.file.add" takes no positional input`},
		{"a seed", func(p *Plugin) { tree(p).Actions[1].Seed = map[string]string{"name": "Label"} }, "a node has its Ref and no columns"},
		{"a target this plugin lacks", func(p *Plugin) { tree(p).Actions[1].Target = "demo.file.nope" }, "does not declare"},
		{"bare onto another plugin", func(p *Plugin) {
			tree(p).Actions[1] = Action{Key: "K", Label: "lock", Target: "lock.add", Source: ActionNode, Bare: true}
		}, "another plugin"},
		{"a key that asks before a page that asks", func(p *Plugin) { tree(p).Actions[1].Confirm = true }, "asks before destructive"},
		{"bare with a required flag nothing seeds", func(p *Plugin) {
			tree(p).Actions[0].Bare = true
			p.Capabilities[2].Inputs = append(p.Capabilities[2].Inputs, Field{Name: "as", Type: String, Help: "f", Required: true})
		}, `requires "as"`},
		{"one key on a row and on a node", func(p *Plugin) {
			tree(p).Actions = append(tree(p).Actions, Action{Key: "x", Label: "drop", Target: "demo.file.rm", Source: ActionRow})
		}, `binds "x" twice`},
		{"one key on the nodes of a section and on the whole view", func(p *Plugin) {
			tree(p).Actions = append(tree(p).Actions, Action{Key: "a", Label: "drop", Target: "demo.file.rm", Source: ActionNode, Section: "files"})
		}, "on a section's rows and on the whole view"},
		{"a section that is not an ID", func(p *Plugin) { tree(p).Actions[1].Section = "Has Space" }, "section ID"},
	} {
		t.Run(tc.name, func(t *testing.T) { refused(t, browsing(), tc.mutate, tc.wantSub) })
	}
}

// What a key's value is beneath is read off the call on screen, so what it names has
// to be there to read in every call, and to be a path on both sides.
func TestWhatAValueIsBeneathIsAPathTheCallAlwaysHas(t *testing.T) {
	tree := func(p *Plugin) *Capability { return &p.Capabilities[0] }
	for _, tc := range []struct {
		name    string
		mutate  func(*Plugin)
		wantSub string
	}{
		{"an input that is not there", func(p *Plugin) { tree(p).Actions[0].Under = "folder" }, `does not declare input "folder"`},
		{"an input that is no path", func(p *Plugin) { tree(p).Actions[0].Under = "prefix" }, `"prefix" is a string`},
		{"a path a call may leave out", func(p *Plugin) { tree(p).Actions[0].Under = "elsewhere" }, "neither required nor given a default"},
		{"a target that takes no path", func(p *Plugin) { tree(p).Actions[1].Under = "root" }, `"demo.file.rm" takes "name" as a string`},
		{"a target with no positional", func(p *Plugin) {
			p.Capabilities[1].Actions[0] = Action{Key: "enter", Label: "open", Target: "demo.file.add", Source: ActionRow, Under: "root",
				Seed: map[string]string{"owner": "Owner"}}
			p.Capabilities[4].Inputs = append(p.Capabilities[4].Inputs, Field{Name: "owner", Type: String, Help: "whose", Required: true})
		}, `"demo.file.add" takes no positional input`},
		{"an action on the page", func(p *Plugin) {
			tree(p).Actions[0].Source, tree(p).Actions[0].Key = ActionSelf, "o"
		}, "only a key on a row or a node"},
		{"an action on nothing", func(p *Plugin) {
			tree(p).Actions[0].Source, tree(p).Actions[0].Key = ActionNone, "o"
		}, "only a key on a row or a node"},
		{"another plugin's capability", func(p *Plugin) {
			tree(p).Actions[0].Target = "fs.hash"
		}, "another plugin's capability"},
	} {
		t.Run(tc.name, func(t *testing.T) { refused(t, browsing(), tc.mutate, tc.wantSub) })
	}
}

// boxed is a plugin whose listing and whose tree are of what one file holds, and whose
// page is known by that file and by what a line of them is called.
func boxed() Plugin {
	file := Field{Name: "file", Type: Path, Help: "the box", Required: true, Positional: true}
	open := func(source ActionSource) []Action {
		return []Action{{Key: "enter", Label: "open", Target: "demo.box.show", Source: source, Bare: true,
			Seed: map[string]string{"file": FromPage}}}
	}
	return Plugin{
		Name:    "demo",
		Summary: "demo plugin",
		Capabilities: []Capability{
			{ID: "demo.box.list", Summary: "what a box holds", Safety: Read, Run: noop, Actions: open(ActionRow), Inputs: []Field{file,
				{Name: "prefix", Type: String, Help: "names that start so"},
				{Name: "pass", Type: Secret, Help: "what opens it", Default: "x"},
				{Name: "mine", Type: Path, Help: "a folder of this machine", Default: ".", Local: true},
				{Name: "deep", Type: Bool, Help: "at any depth", Default: true},
				{Name: "part", Type: String, Help: "which part of it", Default: "a"}}},
			{ID: "demo.box.tree", Summary: "what a box holds", Safety: Read, Run: noop, Actions: open(ActionNode), Inputs: []Field{file}},
			{ID: "demo.box.show", Summary: "one thing in a box", Safety: Read, Run: noop, Inputs: []Field{file,
				{Name: "entry", Type: String, Help: "what it is called", Required: true, Positional: true},
				{Name: "prefix", Type: String, Help: "names that start so"},
				{Name: "pass", Type: Secret, Help: "what opens it"},
				{Name: "mine", Type: Path, Help: "a folder of this machine"},
				{Name: "deep", Type: Bool, Help: "at any depth"},
				{Name: "part", Type: Int, Help: "which part of it"}}},
			{ID: "demo.box.empty", Summary: "empty a box", Safety: Write, Run: noop, Inputs: []Field{file}},
		},
	}
}

// What a record is known by can be half on the page and half on its line, and the key says
// which half it reads where. The line's goes to the next place the target has.
func TestAKeyCanTakePartOfItsRecordFromThePage(t *testing.T) {
	if err := boxed().Validate(); err != nil {
		t.Fatalf("a key that hands on the file its list is of was refused: %v", err)
	}
	// A required flag is given by the page as one is by a column, whatever its type.
	flagged := boxed()
	flagged.Capabilities[2].Inputs[0].Positional = false
	if err := flagged.Validate(); err != nil {
		t.Errorf("a required flag the page gives was refused: %v", err)
	}
	// What the row has no column for is left alone in the place that is the row's.
	alone := boxed()
	alone.Capabilities[2].Inputs[1].Required = false
	alone.Capabilities[0].Actions[0].Bare = false
	alone.Capabilities[0].Actions[0].Seed["entry"] = NoColumn
	if err := alone.Validate(); err != nil {
		t.Errorf("a key that leaves the row's own place alone was refused: %v", err)
	}

	listed := func(p *Plugin) *Action { return &p.Capabilities[0].Actions[0] }
	instead := func(input string) func(*Plugin) {
		return func(p *Plugin) { listed(p).Seed = map[string]string{input: FromPage, "file": "File"} }
	}
	for _, tc := range []struct {
		name    string
		mutate  func(*Plugin)
		wantSub string
	}{
		{"one the page does not take", instead("entry"), `"demo.box.list" does not declare it`},
		{"one of another type", instead("part"), "of type string there and int here"},
		{"a secret", instead("pass"), "a secret names no record"},
		{"one only a person gives", instead("mine"), "Local"},
		{"a switch", instead("deep"), "names no record"},
		{"one a call may leave out", instead("prefix"), "neither required nor given a default"},
		{"a key on the record's page", func(p *Plugin) { listed(p).Key, listed(p).Source = "o", ActionSelf }, "only a key on a row or a node"},
		{"a key on nothing", func(p *Plugin) { listed(p).Key, listed(p).Source, listed(p).Bare = "o", ActionNone, false }, "from a source it does not have"},
		{"another plugin's capability", func(p *Plugin) { listed(p).Target, listed(p).Bare = "fs.show", false }, "another plugin's capability"},
		{"nothing left for the row to say", func(p *Plugin) { listed(p).Target = "demo.box.empty" }, "takes nothing a row can fill"},
		{"nothing left for the node to say", func(p *Plugin) { p.Capabilities[1].Actions[0].Target = "demo.box.empty" }, "takes no positional input"},
		{"a column beside it on a node", func(p *Plugin) { p.Capabilities[1].Actions[0].Seed["entry"] = "Name" }, "a node has its Ref and no columns"},
	} {
		t.Run(tc.name, func(t *testing.T) { refused(t, boxed(), tc.mutate, tc.wantSub) })
	}
}

// A node gives one name, so a key that asks for nothing cannot open what needs two: it was
// admitted, and every press of it was refused for the input nobody was shown a box for.
func TestAKeyOnANodeThatRunsAtOnceHasEveryPlaceFilled(t *testing.T) {
	refused(t, boxed(), func(p *Plugin) { p.Capabilities[1].Actions[0].Seed = nil }, `requires "entry"`)
}

func refused(t *testing.T, p Plugin, mutate func(*Plugin), wantSub string) {
	t.Helper()
	mutate(&p)
	err := p.Validate()
	if err == nil {
		t.Fatalf("accepted; want an error mentioning %q", wantSub)
	}
	if !strings.Contains(err.Error(), wantSub) {
		t.Errorf("error %q does not mention %q", err, wantSub)
	}
}

// A target that requires nothing and has its place from the page is told which record by the
// optional flag a column fills, as the history of a branch is. A flag that nothing fills says
// nothing of the row, and one that a list or a person gives cannot be read off it.
func TestAKeyOnARowCanBeForAnOptionalFlag(t *testing.T) {
	history := func(flag Field, seed map[string]string) Plugin {
		p := boxed()
		p.Capabilities[3].Inputs = append(p.Capabilities[3].Inputs, flag)
		p.Capabilities[0].Actions[0] = Action{Key: "enter", Label: "empty", Target: "demo.box.empty", Source: ActionRow, Seed: seed}
		return p
	}
	of := map[string]string{"file": FromPage, "since": "Name"}
	since := Field{Name: "since", Type: String, Help: "what to start at"}
	if err := history(since, of).Validate(); err != nil {
		t.Errorf("a key for the flag its row fills was refused: %v", err)
	}
	local, list := since, since
	local.Local, list.Type = true, StringSlice
	for name, p := range map[string]Plugin{
		"a flag nothing fills": history(since, map[string]string{"file": FromPage}),
		"a flag left alone":    history(Field{Name: "prefix", Type: String, Help: "p"}, map[string]string{"file": FromPage, "prefix": NoColumn}),
		"a Local flag":         history(local, of),
		"a list":               history(list, of),
	} {
		t.Run(name, func(t *testing.T) { refused(t, p, func(*Plugin) {}, "takes nothing a row can fill") })
	}
}
