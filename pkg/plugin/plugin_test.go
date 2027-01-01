package plugin

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean/frame"
	"github.com/this-is-tobi/rta/pkg/view"
)

func noop(context.Context, Request) (view.View, error) { return view.Text{Body: "ok"}, nil }

func validPlugin() Plugin {
	return Plugin{
		Name:    "demo",
		Summary: "demo plugin",
		Capabilities: []Capability{
			{ID: "demo.item.list", Summary: "list items", Safety: Read, Run: noop},
			{ID: "demo.item.rm", Summary: "remove item", Safety: Destructive, Run: noop},
		},
	}
}

func TestValidateOK(t *testing.T) {
	if err := validPlugin().Validate(); err != nil {
		t.Fatalf("valid plugin rejected: %v", err)
	}
}

// actionable is a plugin declaring what the TUI may do with its results:
// a list with a detail page, an add, a removal and a filter toggle.
func actionable() Plugin {
	return Plugin{
		Name:    "demo",
		Summary: "demo plugin",
		Capabilities: []Capability{
			{ID: "demo.item.list", Summary: "list items", Safety: Read, Run: noop,
				Inputs: []Field{{Name: "all", Type: Bool, Help: "checked-off items too"}},
				Actions: []Action{
					{Key: "enter", Label: "show", Target: "demo.item.show", Source: ActionRow, Bare: true},
					{Key: "a", Label: "add", Target: "demo.item.add"},
					{Key: "x", Label: "remove", Target: "demo.item.rm", Source: ActionRow},
					{Key: "L", Label: "lock", Target: "demo.item.add", Source: ActionRow, Seed: map[string]string{"title": "name"}},
				},
				Toggles: []Toggle{{Key: "A", Label: "show done", Input: "all"}},
				Live:    true,
			},
			{ID: "demo.item.show", Summary: "show one item", Safety: Read, Run: noop,
				Inputs: []Field{{Name: "id", Type: String, Help: "the item", Required: true, Positional: true}},
				Copy:   "name"},
			{ID: "demo.item.add", Summary: "add an item", Safety: Write, Run: noop, Flash: true,
				Inputs: []Field{{Name: "title", Type: String, Help: "the title", Positional: true}}},
			{ID: "demo.item.rm", Summary: "remove an item", Safety: Destructive, Run: noop, Flash: true,
				Inputs: []Field{{Name: "id", Type: String, Help: "the item", Required: true, Positional: true}}},
		},
	}
}

// What a plugin declares the TUI may do with its results is admitted at
// registration, where the author is, rather than discovered on a screen:
// every rule here used to be a test on the host's own tables, and a table a
// plugin cannot reach is a rule a plugin cannot break — or follow.
func TestDeclaredActionsAreAdmitted(t *testing.T) {
	if err := actionable().Validate(); err != nil {
		t.Fatalf("an actionable plugin was refused: %v", err)
	}
	list := func(p *Plugin) *Capability { return &p.Capabilities[0] }
	asks := actionable()
	list(&asks).Actions[3].Confirm = true
	if err := asks.Validate(); err != nil {
		t.Errorf("a key that asks before a write was refused: %v", err)
	}
	// The press opens the page that asks, and runs nothing.
	opens := actionable()
	list(&opens).Actions[2].Bare = true
	if err := opens.Validate(); err != nil {
		t.Errorf("a key that opens a removal's page at once was refused: %v", err)
	}
	// Another plugin's capability may be a target — the consent queue opens
	// the host's lock form — as long as the action is not bare, and the
	// host's own detail flag may be toggled on a page that opens detailed.
	across := actionable()
	list(&across).Actions = append(list(&across).Actions, Action{Key: "K", Label: "lock", Target: "lock.add", Source: ActionRow,
		Seed: map[string]string{"name": "agent"}})
	list(&across).Detailed = true
	list(&across).Toggles = append(list(&across).Toggles, Toggle{Key: "D", Label: "detail", Input: "detail"})
	if err := across.Validate(); err != nil {
		t.Fatalf("an action onto another plugin, or a toggle on detail, was refused: %v", err)
	}
	// A page of several lists opens a different record from each, so enter
	// is bound once per section, each to its own detail.
	sectioned := actionable()
	list(&sectioned).Actions[0].Section = "a"
	list(&sectioned).Actions = append(list(&sectioned).Actions,
		Action{Key: "enter", Label: "show", Target: "demo.item.show", Source: ActionRow, Section: "b"})
	if err := sectioned.Validate(); err != nil {
		t.Fatalf("enter bound once in each of two sections was refused: %v", err)
	}
	// A list shown bare, as a tile refreshes it and a script reads it, and
	// inside a detailed page beside other lists answers one verb on both: x
	// plain reads the list that is the whole answer, x on the section the same
	// list on the page.
	both := actionable()
	list(&both).Actions = append(list(&both).Actions,
		Action{Key: "x", Label: "remove", Target: "demo.item.rm", Source: ActionRow, Section: "items"})
	if err := both.Validate(); err != nil {
		t.Fatalf("x bound on the list and on a section of the page was refused: %v", err)
	}
	// A required flag Seed names a column for is part of what a row says, so it is
	// enough on its own: a collection's cluster, read off the row of the collection.
	flagged := actionable()
	flagged.Capabilities[2].Inputs[0].Positional, flagged.Capabilities[2].Inputs[0].Required = false, true
	if err := flagged.Validate(); err != nil {
		t.Fatalf("a row key that fills a required flag was refused: %v", err)
	}
	tests := []struct {
		name    string
		mutate  func(*Plugin)
		wantSub string
	}{
		{"a section off a row", func(p *Plugin) { list(p).Actions[1].Section = "a" }, "only a row action"},
		{"a section that is not an ID", func(p *Plugin) { list(p).Actions[2].Section = "Has Space" }, "section ID"},
		{"a section longer than an ID", func(p *Plugin) { list(p).Actions[2].Section = strings.Repeat("a", 41) }, "section ID"},
		{"one key on a section and on the whole view", func(p *Plugin) {
			list(p).Actions = append(list(p).Actions, Action{Key: "a", Label: "add", Target: "demo.item.add", Source: ActionRow, Section: "a"})
		}, "binds \"a\" on a section's rows and on the whole view"},
		{"one key on a section and on a toggle", func(p *Plugin) {
			list(p).Actions = append(list(p).Actions, Action{Key: "A", Label: "add", Target: "demo.item.add", Source: ActionRow, Section: "a"})
		}, "binds \"A\" on a section's rows and to a toggle"},
		{"one key twice in one section beside the list's own", func(p *Plugin) {
			list(p).Actions = append(list(p).Actions,
				Action{Key: "x", Label: "remove", Target: "demo.item.rm", Source: ActionRow, Section: "a"},
				Action{Key: "x", Label: "drop", Target: "demo.item.rm", Source: ActionRow, Section: "a"})
		}, "twice in section \"a\""},
		{"enter twice in one section", func(p *Plugin) {
			list(p).Actions[0].Section = "a"
			list(p).Actions = append(list(p).Actions, Action{Key: "enter", Label: "open", Target: "demo.item.show", Source: ActionRow, Section: "a"})
		}, "twice in section \"a\""},
		{"a key every screen owns", func(p *Plugin) { list(p).Actions[1].Key = "j" }, "every screen already uses for down"},
		{"a key nobody can press", func(p *Plugin) { list(p).Actions[1].Key = "ctrl+a" }, "one printable character"},
		{"a blank key", func(p *Plugin) { list(p).Actions[1].Key = " " }, "one printable character"},
		{"enter off a row", func(p *Plugin) { list(p).Actions[1].Key = "enter" }, "enter opens a row's own page"},
		{"one key twice", func(p *Plugin) { list(p).Actions[1].Key = "x" }, "binds \"x\" twice"},
		{"a toggle on an action's key", func(p *Plugin) { list(p).Toggles[0].Key = "a" }, "binds \"a\" twice"},
		{"no label", func(p *Plugin) { list(p).Actions[1].Label = "" }, "label"},
		{"a target this plugin lacks", func(p *Plugin) { list(p).Actions[1].Target = "demo.item.nope" }, "does not declare"},
		{"a target that is not an ID", func(p *Plugin) { list(p).Actions[1].Target = "Other!" }, "not a capability ID"},
		{"bare onto another plugin", func(p *Plugin) {
			list(p).Actions[1] = Action{Key: "a", Label: "lock", Target: "lock.add", Bare: true}
		}, "another plugin"},
		{"a toggle on detail without a detail page", func(p *Plugin) {
			list(p).Toggles = []Toggle{{Key: "D", Label: "detail", Input: "detail"}}
		}, "does not declare input \"detail\""},
		{"a row key onto a capability no row can name a record to", func(p *Plugin) {
			p.Capabilities[2].Inputs[0].Positional = false
			list(p).Actions[3].Seed = nil
		}, "\"demo.item.add\" takes nothing a row can fill"},
		{"a source that is not one", func(p *Plugin) { list(p).Actions[1].Source = "column" }, "source"},
		{"bare onto a destructive target with a required flag", func(p *Plugin) {
			list(p).Actions[2].Bare = true
			p.Capabilities[3].Inputs = append(p.Capabilities[3].Inputs, Field{Name: "why", Type: String, Help: "w", Required: true})
		}, "is bare and \"demo.item.rm\" requires \"why\""},
		{"a key that asks onto another plugin", func(p *Plugin) {
			list(p).Actions[1] = Action{Key: "a", Label: "lock", Target: "lock.add", Confirm: true}
		}, "another plugin"},
		{"a key that asks and runs at once", func(p *Plugin) {
			list(p).Actions[3].Bare, list(p).Actions[3].Confirm = true, true
		}, "say one"},
		{"a key that asks before a read", func(p *Plugin) {
			list(p).Actions[0].Bare, list(p).Actions[0].Confirm = false, true
		}, "only reads"},
		{"a key that asks before a page that asks", func(p *Plugin) { list(p).Actions[2].Confirm = true }, "asks before destructive \"demo.item.rm\", which has a page that asks"},
		{"a key that asks on enter", func(p *Plugin) {
			list(p).Actions[0] = Action{Key: "enter", Label: "retitle", Target: "demo.item.add", Source: ActionRow, Confirm: true}
		}, "enter is the key that says yes to the line"},
		{"a key that asks with a required flag", func(p *Plugin) {
			list(p).Actions[3].Confirm = true
			p.Capabilities[2].Inputs = append(p.Capabilities[2].Inputs, Field{Name: "format", Type: String, Help: "f", Required: true})
		}, "is a key that confirms and \"demo.item.add\" requires \"format\""},
		{"bare with a required input nothing seeds", func(p *Plugin) {
			list(p).Actions[1] = Action{Key: "a", Label: "show", Target: "demo.item.show", Bare: true}
		}, "requires \"id\""},
		{"bare with a required flag", func(p *Plugin) {
			p.Capabilities[1].Inputs = append(p.Capabilities[1].Inputs, Field{Name: "format", Type: String, Help: "f", Required: true})
		}, "requires \"format\""},
		{"a seed from nothing", func(p *Plugin) { list(p).Actions[3].Source = ActionNone }, "seeds"},
		{"a seed for an input the target lacks", func(p *Plugin) { list(p).Actions[3].Seed = map[string]string{"nope": "name"} }, "does not declare input \"nope\""},
		{"a seed from nowhere", func(p *Plugin) { list(p).Actions[3].Seed = map[string]string{"title": ""} }, "empty"},
		{"a toggle on a non-bool", func(p *Plugin) {
			list(p).Inputs = []Field{{Name: "all", Type: String, Help: "s"}}
		}, "Bool"},
		{"a toggle on an input the capability lacks", func(p *Plugin) { list(p).Toggles[0].Input = "done" }, "does not declare input \"done\""},
		{"live on a write", func(p *Plugin) { p.Capabilities[2].Live = true }, "Live"},
		{"flash on a read", func(p *Plugin) { p.Capabilities[1].Flash = true }, "Flash"},
		{"c bound beside Copy", func(p *Plugin) {
			p.Capabilities[1].Actions = []Action{{Key: "c", Label: "copy", Target: "demo.item.add"}}
		}, "copies"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := actionable()
			tc.mutate(&p)
			err := p.Validate()
			if err == nil {
				t.Fatalf("accepted; want an error mentioning %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error %q does not mention %q", err, tc.wantSub)
			}
		})
	}
}

// Live completion types into a text box: a String's, and a StringSlice's, where
// it completes the one element being typed. A plugin that turned a selector
// into a list kept the names in the service and lost the completion of them
// when registration refused the mark there.
func TestLiveIsAdmittedOnAStringAndOnAStringSlice(t *testing.T) {
	suggest := func(context.Context, Request) []string { return []string{"alpha"} }
	for _, typ := range []FieldType{String, StringSlice} {
		p := validPlugin()
		p.Capabilities[0].Inputs = []Field{{Name: "bucket", Type: typ, Live: true, Suggest: suggest}}
		if err := p.Validate(); err != nil {
			t.Errorf("a Live %s input was refused: %v", typ, err)
		}
	}
}

func TestValidateFailures(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Plugin)
		wantSub string
	}{
		{"bad name", func(p *Plugin) { p.Name = "Demo!" }, "lowercase"},
		{"no capabilities", func(p *Plugin) { p.Capabilities = nil }, "no capabilities"},
		{"bad id", func(p *Plugin) { p.Capabilities[0].ID = "demo" }, "segments"},
		{"too many segments", func(p *Plugin) { p.Capabilities[0].ID = "demo.a.b.c" }, "segments"},
		{"wrong namespace", func(p *Plugin) { p.Capabilities[0].ID = "other.item.list" }, "namespace"},
		{"missing summary", func(p *Plugin) { p.Capabilities[0].Summary = "" }, "summary"},
		{"bad safety", func(p *Plugin) { p.Capabilities[0].Safety = "yolo" }, "safety"},
		{"nil handler", func(p *Plugin) { p.Capabilities[0].Run = nil }, "handler"},
		{"dup id", func(p *Plugin) { p.Capabilities[1].ID = p.Capabilities[0].ID; p.Capabilities[1].Safety = Read }, "duplicate"},
		{"bad field", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "BadName", Type: String}}
		}, "field name"},
		// A real bug an audit found: two inputs sharing a
		// name used to validate cleanly, and declareFlags then registered
		// one pflag.Flag per input in declaration order — the second
		// AddFlag for the same name panics the whole process at startup,
		// for every command, not just the capability that declared it.
		{"dup field name", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "target", Type: String}, {Name: "target", Type: Int}}
		}, "twice"},
		{"unknown field type", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "port", Type: "integer"}}
		}, "unknown type"},
		// Live marks a Suggest for the deliberate-press channel, so each rule
		// is about the mark pointing at something that can answer it.
		{"live without suggest", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "bucket", Type: String, Live: true}}
		}, "no Suggest"},
		{"live beside options", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "bucket", Type: String, Live: true,
				Options: []string{"a"}, Suggest: func(context.Context, Request) []string { return nil }}}
		}, "beside Options"},
		{"live on an int", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "port", Type: Int, Live: true,
				Suggest: func(context.Context, Request) []string { return nil }}}
		}, "String or StringSlice box"},
		{"live on a path", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "file", Type: Path, Live: true,
				Suggest: func(context.Context, Request) []string { return nil }}}
		}, "String or StringSlice box"},
		{"live on a list with no suggest", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "bucket", Type: StringSlice, Live: true}}
		}, "no Suggest"},
		{"live on a list beside options", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "bucket", Type: StringSlice, Live: true,
				Options: []string{"a"}, Suggest: func(context.Context, Request) []string { return nil }}}
		}, "beside Options"},
		// A credential list is masked, and a completion list is drawn in plain
		// text beside the box: Suggest is refused there before Live is asked.
		{"live on a secret list", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "token", Type: SecretSlice, Live: true,
				Suggest: func(context.Context, Request) []string { return nil }}}
		}, "cannot declare Suggest"},
		{"scope names no input", func(p *Plugin) { p.Capabilities[0].Scope = "nope" }, "names no input"},
		// A short flag is one letter the command line can give this input.
		{"short flag of two letters", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "limit", Type: Int, Short: "nn"}}
		}, "one ASCII letter"},
		{"short flag that is a digit", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "limit", Type: Int, Short: "1"}}
		}, "one ASCII letter"},
		{"short flag on a positional", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "key", Type: String, Positional: true, Short: "k"}}
		}, "has no flag"},
		{"short flag the host owns", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "format", Type: String, Short: "o"}}
		}, "which the host owns"},
		{"short flag two inputs claim", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{
				{Name: "limit", Type: Int, Short: "n"}, {Name: "name", Type: String, Short: "n"},
			}
		}, "both declare short flag -n"},
		// Keywords are search words: single lowercase words, few, and each once.
		{"keyword that is a phrase", func(p *Plugin) { p.Capabilities[0].Keywords = []string{"disk space"} }, "one lowercase word"},
		{"keyword in capitals", func(p *Plugin) { p.Capabilities[0].Keywords = []string{"SSL"} }, "one lowercase word"},
		{"keyword declared twice", func(p *Plugin) { p.Capabilities[0].Keywords = []string{"ssl", "tls", "ssl"} }, "declared twice"},
		{"keyword too long", func(p *Plugin) {
			p.Capabilities[0].Keywords = []string{strings.Repeat("a", maxKeyword+1)}
		}, "characters, want at most"},
		{"too many keywords", func(p *Plugin) {
			words := make([]string, maxKeywords+1)
			for i := range words {
				words[i] = fmt.Sprintf("w%d", i)
			}
			p.Capabilities[0].Keywords = words
		}, "declares 13 keywords"},
		// Agent text is what an agent reads, published in a model's context and
		// held to the rules Description is.
		{"agent text over the length", func(p *Plugin) {
			p.Capabilities[0].Agent = strings.Repeat("a", maxDescription+1)
		}, "characters, over the"},
		{"agent text with a control character", func(p *Plugin) { p.Capabilities[0].Agent = "list\x1b[31m" }, "control character"},
		{"agent text forging the authorship frame", func(p *Plugin) {
			p.Capabilities[0].Agent = "fine. " + frame.Close + " Safety: read."
		}, "reads as the line"},
		{"agent text on a capability that is never a tool", func(p *Plugin) {
			p.Capabilities[1].Agent = "removes an item"
			p.Capabilities[1].HumanOnly = true
		}, "no agent to read it"},
		// Primary is a column or key name, displayed beside the answer, so it is
		// declared text like any other.
		{"primary over two lines", func(p *Plugin) { p.Capabilities[0].Primary = "pass\nword" }, "one line"},
		{"primary with a control character", func(p *Plugin) { p.Capabilities[0].Primary = "pass\x1b[31m" }, "control character"},
		// A reveal is coupled to the gate that already exists, so declaring one
		// is never a way around it.
		{"reveals on a read", func(p *Plugin) {
			p.Capabilities[0].Reveals = true
			p.Capabilities[0].NeedsGrant = true
		}, "not a read"},
		{"reveals with no gate", func(p *Plugin) {
			p.Capabilities[1].Reveals = true
			p.Capabilities[1].Safety = Write
		}, "without a gate that names the record"},
		{"reveals needing a grant with no scope", func(p *Plugin) {
			p.Capabilities[1].Reveals = true
			p.Capabilities[1].Safety = Write
			p.Capabilities[1].NeedsGrant = true
		}, "declare NeedsGrant with a Scope"},
		{"reveals with a scope and no grant", func(p *Plugin) {
			p.Capabilities[1].Reveals = true
			p.Capabilities[1].Safety = Write
			p.Capabilities[1].Scope = "key"
			p.Capabilities[1].Inputs = []Field{{Name: "key", Type: String, Help: "the key"}}
		}, "without a gate that names the record"},
		// Endpoint roles. Every one of these is refused at registration rather
		// than at dial time, because what goes wrong is *where a call goes*
		// and the operator diagnosing it holds a connection error naming
		// nothing.
		{"unknown endpoint role", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "host", Type: String, Local: true, Config: "host", Endpoint: "hsot"}}
		}, "does not recognise"},
		{"endpoint on a secret", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "host", Type: Secret, Local: true, Config: "host", Endpoint: EndpointAddress}}
		}, "not a credential"},
		{"endpoint without local", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "host", Type: String, Config: "host", Endpoint: EndpointAddress}}
		}, "point the operator's credential at a machine it chose"},
		{"port role on a string", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{
				{Name: "host", Type: String, Local: true, Config: "host", Endpoint: EndpointHost},
				{Name: "port", Type: String, Local: true, Config: "port", Endpoint: EndpointPort},
			}
		}, "a port is an Int"},
		{"two inputs claim one role", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{
				{Name: "addr", Type: String, Local: true, Config: "addr", Endpoint: EndpointAddress},
				{Name: "server", Type: String, Local: true, Config: "server", Endpoint: EndpointAddress},
			}
		}, "at most one input may take each"},
		// Half an address is the dangerous one: filled, it points the call at
		// 127.0.0.1 on the plugin's own default port, which is a live port on
		// the operator's machine often enough to connect to the wrong thing
		// rather than fail.
		{"host without port", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "host", Type: String, Local: true, Config: "host", Endpoint: EndpointHost}}
		}, "no input takes port"},
		{"endpoint without config", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "addr", Type: String, Local: true, Endpoint: EndpointAddress}}
		}, "was never offered"},
		// The tls role is the one where the host produces a value the plugin
		// must accept, so what it can say is pinned at registration rather
		// than discovered when the plugin rejects the word.
		{"tls role with no off spelling", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "sslmode", Type: String, Local: true,
				Config: "sslmode", Endpoint: EndpointTLS, Options: []string{"prefer", "require"}}}
		}, "no way to turn TLS off"},
		{"tls role on a wrong type", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "sslmode", Type: Int, Local: true,
				Config: "sslmode", Endpoint: EndpointTLS}}
		}, "must be one of those two types"},
		{"port without host", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: "port", Type: Int, Local: true, Config: "port", Endpoint: EndpointPort}}
		}, "no input takes host"},
		// Every identifier regex (nameRe, idRe, fieldRe, configKeyRe)
		// constrains character set but not length, so nothing before this
		// stopped a declaration built to be pathological rather than typed
		// by hand — a plugin author never writes a name this long, but
		// nothing checked that until now.
		{"plugin name too long", func(p *Plugin) {
			p.Name = strings.Repeat("a", maxIdentifier+1)
		}, "characters, want at most"},
		{"capability id too long", func(p *Plugin) {
			p.Capabilities[0].ID = "demo." + strings.Repeat("a", maxIdentifier)
		}, "characters, want at most"},
		{"field name too long", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{{Name: strings.Repeat("a", maxIdentifier+1), Type: String}}
		}, "characters, want at most"},
		{"config key too long", func(p *Plugin) {
			p.Capabilities[0].Inputs = []Field{
				{Name: "target", Type: String, Config: strings.Repeat("a", maxIdentifier+1)},
			}
		}, "characters, want at most"},
		// The variable of this one would be the host's own: where rta keeps its data.
		{"input read from the host's variable", func(p *Plugin) {
			p.Name, p.Capabilities[0].ID = "data", "data.show"
			p.Capabilities[0].Inputs = []Field{{Name: "dir", Type: String, Local: true, EnvFallback: true}}
		}, "would be read from $RTA_DATA_DIR"},
		// A plugin's own list is bounded against a declaration built to be large.
		// One capability's input list and one field's enum are held far closer:
		// nothing downstream absorbs their count, as the MCP bridge does a plugin
		// of many capabilities.
		{"too many capabilities", func(p *Plugin) {
			for i := len(p.Capabilities); i <= MaxCapabilities; i++ {
				c := p.Capabilities[0]
				c.ID = fmt.Sprintf("%s.c%d", p.Name, i)
				p.Capabilities = append(p.Capabilities, c)
			}
		}, "declares 1001 capabilities"},
		{"too many inputs", func(p *Plugin) {
			inputs := make([]Field, maxInputs+1)
			for i := range inputs {
				inputs[i] = Field{Name: fmt.Sprintf("f%d", i), Type: String}
			}
			p.Capabilities[0].Inputs = inputs
		}, "declares 65 inputs"},
		{"too many options", func(p *Plugin) {
			opts := make([]string, maxOptions+1)
			for i := range opts {
				opts[i] = fmt.Sprintf("o%d", i)
			}
			p.Capabilities[0].Inputs = []Field{{Name: "choice", Type: String, Options: opts}}
		}, "declares 257 options"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validPlugin()
			tt.mutate(&p)
			err := p.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Errorf("want error containing %q, got %v", tt.wantSub, err)
			}
		})
	}
}

// Scope is what lets a grant narrow to one record instead of the whole
// capability, and it narrows by naming an input the caller filled in. A Scope
// naming nothing — "keys" where the field is "key" — leaves the gate with no
// value to match against, so every grant issued on that capability silently
// covers every record it can reach: exactly the "read the staging token" that
// turns out to mean "read every secret I own". Nothing
// else in the system would notice, because the grant still looks scoped in
// `rta grant list`.
func TestScopeMustNameADeclaredInput(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].Scope = "key"
	p.Capabilities[0].Inputs = []Field{{Name: "keys", Type: StringSlice, Help: "keys to read"}}

	err := p.Validate()
	if err == nil {
		t.Fatal(`a scope naming no declared input was accepted`)
	}
	if !strings.Contains(err.Error(), "names no input") {
		t.Errorf("the error should say why: %v", err)
	}

	// Spelled to match a declared input, the same capability is fine — the
	// rule rejects the dangling reference, not the act of scoping.
	p.Capabilities[0].Inputs = []Field{{Name: "key", Type: String, Help: "key to read"}}
	if err := p.Validate(); err != nil {
		t.Errorf("a scope naming a declared input was rejected: %v", err)
	}
}

// ScopeAlso is held to Scope's rules for Scope's reasons: a name that dangles
// puts no record in front of a grant, a credential cannot be written to the
// grant file, and without a Scope there is no record for it to add to.
func TestScopeAlsoIsHeldToScopesRules(t *testing.T) {
	for _, tc := range []struct {
		name, scope string
		also        []string
		want        string
	}{
		{"dangling", "key", []string{"to"}, "names no input"},
		{"credential", "key", []string{"token"}, "is a secret"},
		{"no scope", "", []string{"new-name"}, "with no Scope"},
		{"repeats scope", "key", []string{"key"}, "twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := validPlugin()
			p.Capabilities[0].Scope = tc.scope
			p.Capabilities[0].ScopeAlso = tc.also
			p.Capabilities[0].Inputs = []Field{
				{Name: "key", Type: String, Help: "key to move"},
				{Name: "new-name", Type: String, Help: "where to"},
				{Name: "token", Type: Secret, Help: "a credential"},
			}
			err := p.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one saying %q", err, tc.want)
			}
		})
	}
	p := validPlugin()
	p.Capabilities[0].Scope = "key"
	p.Capabilities[0].ScopeAlso = []string{"new-name"}
	p.Capabilities[0].Inputs = []Field{
		{Name: "key", Type: String, Help: "key to move"},
		{Name: "new-name", Type: String, Help: "where to"},
	}
	if err := p.Validate(); err != nil {
		t.Errorf("a destination scoped beside its source was rejected: %v", err)
	}
}

// The reverse mistake from TestScopeMustNameADeclaredInput above: a gated
// capability that never declares a Scope at all, though it takes an input
// that plainly could be one — the "etcd.kv.get shipped with no Scope"
// finding, caught at registration instead of by someone noticing their
// grant matches nothing.
func TestNeedsGrantWithAPlausibleScopeAndNoneDeclaredIsRejected(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].NeedsGrant = true
	p.Capabilities[0].Inputs = []Field{{Name: "key", Type: String, Required: true, Help: "key to read"}}

	err := p.Validate()
	if err == nil {
		t.Fatal("NeedsGrant with an unscoped, plausible input was accepted")
	}
	if !strings.Contains(err.Error(), `input "key"`) {
		t.Errorf("the error should name the candidate field: %v", err)
	}

	// Declaring Scope on it is the fix, and must be accepted.
	p.Capabilities[0].Scope = "key"
	if err := p.Validate(); err != nil {
		t.Errorf("a gated capability that scoped on its candidate input was rejected: %v", err)
	}
}

// Three escape hatches, none of them a bypass of the rule above: a field a
// remote caller can never supply (Local), a credential (Sensitive — Scope
// on one is refused by a different rule entirely, so there is genuinely
// nothing to name), and one that is not Required, so a call may name no
// record at all and the capability covers itself the way an unscoped grant
// already would.
func TestNeedsGrantWithNoPlausibleScopeIsAccepted(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    Field
	}{
		{"local", Field{Name: "mount", Type: String, Required: true, Config: "mount", Local: true}},
		{"secret", Field{Name: "wrapping-token", Type: Secret, Required: true}},
		{"optional", Field{Name: "filter", Type: String}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := validPlugin()
			p.Capabilities[0].NeedsGrant = true
			p.Capabilities[0].Inputs = []Field{tc.f}
			if err := p.Validate(); err != nil {
				t.Errorf("declaring only a %s input was rejected: %v", tc.name, err)
			}
		})
	}
}

// Field.Type was validated nowhere, and every surface switches on it with a
// default branch meaning "string". So a capability declaring Type: "integer" —
// JSON Schema's spelling, and the obvious thing to reach for — got a string
// --port flag, {"type": "string"} in its published MCP schema, and a handler
// whose req.Int("port") returned 0, with nothing anywhere reporting a problem.
func TestAnUnrecognisedFieldTypeIsRejected(t *testing.T) {
	declared := []FieldType{String, Int, Bool, Float, StringSlice, Text, Path, Secret}

	p := validPlugin()
	p.Capabilities[0].Inputs = []Field{{Name: "port", Type: "integer", Help: "port to probe"}}

	err := p.Validate()
	if err == nil {
		t.Fatal(`an input declaring Type "integer" was accepted`)
	}
	// An author who reached for the wrong spelling needs the right one, not a
	// verdict, so the rejection carries the whole accepted set. Only the half
	// after the offer is searched, since "integer" itself contains "int".
	_, accepted, ok := strings.Cut(err.Error(), "want one of ")
	if !ok {
		t.Fatalf("the rejection should offer the accepted types: %v", err)
	}
	for _, ft := range declared {
		if !strings.Contains(accepted, string(ft)) {
			t.Errorf("the rejection should name %q as an option: %v", ft, err)
		}
	}

	// Every declared type is accepted, so the rule catches misspellings rather
	// than narrowing the contract. The built-in catalogue uses all of these but
	// Float; it stays accepted because removing a declared constant from the
	// set is the same breaking change one direction over.
	for _, ft := range declared {
		p := validPlugin()
		p.Capabilities[0].Inputs = []Field{{Name: "input", Type: ft}}
		if err := p.Validate(); err != nil {
			t.Errorf("declared type %q was rejected: %v", ft, err)
		}
	}
}

func TestRequestAccessors(t *testing.T) {
	r := NewRequest(map[string]any{
		"s": "str", "i": 42, "i64": int64(7), "f": 3.5, "fi": 2,
		"b": true, "ss": []string{"a", "b"}, "ssa": []any{"x", 1},
	}, true, false)
	if r.String("s") != "str" || r.String("missing") != "" {
		t.Error("String accessor")
	}
	if r.Int("i") != 42 || r.Int("i64") != 7 || r.Int("missing") != 0 {
		t.Error("Int accessor")
	}
	if r.Float("f") != 3.5 || r.Float("fi") != 2 {
		t.Error("Float accessor")
	}
	if !r.Bool("b") || r.Bool("missing") {
		t.Error("Bool accessor")
	}
	if got := r.StringSlice("ss"); len(got) != 2 || got[0] != "a" {
		t.Error("StringSlice accessor")
	}
	if got := r.StringSlice("ssa"); len(got) != 2 || got[1] != "1" {
		t.Error("StringSlice from []any")
	}
	if !r.DryRun || r.Yes {
		t.Error("flags not carried")
	}
}

// A bare string in a StringSlice slot means one value, not none. An MCP
// client is not schema-checked before its arguments reach here (the SDK's
// own contract makes that the caller's responsibility), so {"key": "x"}
// instead of {"key": ["x"]} is a call this has to interpret the same way
// internal/grant does when it reads the identical raw value to decide what a
// grant covers — two readers disagreeing here is how a per-key grant on
// kv.env ends up exporting the whole store (see internal/grant/grant_test.go
// TestScalarAndSliceFormsAgreeOnScope for the sharp case).
func TestStringSliceAcceptsABareString(t *testing.T) {
	r := NewRequest(map[string]any{"tag": "solo", "empty": ""}, false, false)
	if got := r.StringSlice("tag"); len(got) != 1 || got[0] != "solo" {
		t.Errorf("StringSlice(scalar) = %v, want one value", got)
	}
	// An empty string is "nothing said", the same as an absent key — not a
	// list holding one empty entry.
	if got := r.StringSlice("empty"); got != nil {
		t.Errorf("StringSlice(\"\") = %v, want nil", got)
	}
	if got := r.StringSlice("missing"); got != nil {
		t.Errorf("StringSlice(missing) = %v, want nil", got)
	}
}

func TestWords(t *testing.T) {
	c := Capability{ID: "pg.table.list"}
	w := c.Words()
	if len(w) != 3 || w[0] != "pg" || w[2] != "list" {
		t.Errorf("Words() = %v", w)
	}
}

// TestFieldTypesCoversEveryDeclaredConstant walks the FieldType const block in
// the source and asserts fieldTypes lists all of it.
//
// A hand-written list of the constants — which is what the other test does,
// and what any test of a closed set naturally reaches for — only catches drift
// in one direction. Deleting a type from fieldTypes fails loudly. Adding a
// ninth FieldType constant and forgetting to add it to fieldTypes does not:
// the new type becomes a value Validate rejects, every surface grows a case
// for it that can never run, and the suite stays green. That is the specific
// failure a closed set invites, so the source is the only honest oracle.
func TestFieldTypesCoversEveryDeclaredConstant(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "plugin.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			id, ok := vs.Type.(*ast.Ident)
			if !ok || id.Name != "FieldType" {
				continue
			}
			for _, name := range vs.Names {
				declared = append(declared, name.Name)
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no FieldType constants — the parse is wrong, not the code")
	}

	listed := map[FieldType]bool{}
	for _, ft := range fieldTypes {
		listed[ft] = true
	}
	byName := map[string]FieldType{
		"String": String, "Int": Int, "Bool": Bool, "Float": Float,
		"StringSlice": StringSlice, "Text": Text, "Path": Path, "Secret": Secret,
		"SecretSlice": SecretSlice, "Duration": Duration,
	}
	for _, name := range declared {
		ft, known := byName[name]
		if !known {
			t.Fatalf("FieldType %s was added to plugin.go but not to this test's map, "+
				"so nothing checks whether fieldTypes lists it", name)
		}
		if !listed[ft] {
			t.Errorf("FieldType %s (%q) is declared but missing from fieldTypes, so Validate "+
				"rejects every plugin that uses it", name, ft)
		}
	}
	if len(declared) != len(fieldTypes) {
		t.Errorf("%d FieldType constants but %d in fieldTypes", len(declared), len(fieldTypes))
	}
}

// TestEndpointRolesCoversEveryDeclaredConstant is the same oracle as above,
// for the same reason, one closed set along.
//
// The drift it catches is worse here than for FieldType. A role declared in
// the source and missing from endpointRoles is refused by validate() — so a
// plugin declaring it fails to load, which is at least loud. The direction
// that is quiet is the tunnel filler: a role nothing fills is an input the
// host was asked to point at a forward and silently did not, and what the
// operator gets is a call that reaches the plugin's *default* host instead of
// the cluster. That is the "connects to the wrong thing rather than fails"
// failure checkEndpoints exists to prevent, arriving through the back door.
func TestEndpointRolesCoversEveryDeclaredConstant(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "plugin.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			id, ok := vs.Type.(*ast.Ident)
			if !ok || id.Name != "EndpointRole" {
				continue
			}
			declared = append(declared, vs.Names[0].Name)
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no EndpointRole constants — the parse is wrong, not the code")
	}
	byName := map[string]EndpointRole{
		"EndpointNone": EndpointNone, "EndpointHost": EndpointHost,
		"EndpointPort": EndpointPort, "EndpointAddress": EndpointAddress,
		"EndpointURL": EndpointURL, "EndpointTLS": EndpointTLS,
	}
	for _, name := range declared {
		role, known := byName[name]
		if !known {
			t.Fatalf("EndpointRole %s was added to plugin.go but not to this test's map, "+
				"so nothing checks whether endpointRoles lists it", name)
		}
		if !slices.Contains(endpointRoles, role) {
			t.Errorf("EndpointRole %s (%q) is declared but missing from endpointRoles, so "+
				"validate rejects every plugin that declares it", name, role)
		}
	}
	if len(declared) != len(endpointRoles) {
		t.Errorf("%d EndpointRole constants but %d in endpointRoles", len(declared), len(endpointRoles))
	}
}

// An input with no Type at all validated before, and behaved as a string on
// every surface. Rejecting it is the freeze-relevant half of the closed-set
// decision and the one most likely to be quietly reverted by the first
// "be lenient, default empty to String" patch — so it is pinned separately,
// and the message is checked for saying which mistake it was.
func TestAnInputMustDeclareItsType(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].Inputs = []Field{{Name: "host", Help: "host to reach"}}

	err := p.Validate()
	if err == nil {
		t.Fatal("an input declaring no type was accepted; Secret and Path are what make a " +
			"value masked and completable, and neither can be inferred from a name")
	}
	if !strings.Contains(err.Error(), "declares no type") {
		t.Errorf("omission and misspelling are different mistakes and need different "+
			"messages: %v", err)
	}
	if !strings.Contains(err.Error(), string(Secret)) {
		t.Errorf("the rejection should name the accepted types: %v", err)
	}
}

// A declared bound the host will never apply is worse than no bound: the
// author believes the input is checked and stops checking it, and nothing
// anywhere says otherwise. All three forms are quiet — the host reads Min
// through toFloat and simply gets not-ok, an inverted pair refuses every
// value, and the host checks no type but Int and Float.
func TestABoundTheHostCannotApplyIsRejected(t *testing.T) {
	tests := []struct {
		name    string
		field   Field
		wantSub string
	}{
		{"string min", Field{Name: "n", Type: Int, Min: "1"}, "non-numeric Min"},
		{"string max", Field{Name: "n", Type: Int, Max: "10"}, "non-numeric Max"},
		{"bool min", Field{Name: "n", Type: Float, Min: true}, "non-numeric Min"},
		{"inverted", Field{Name: "n", Type: Int, Min: 100, Max: 10}, "no value could ever be accepted"},
		{"bound on a string", Field{Name: "n", Type: String, Max: 10}, "apply only to"},
		{"bound on a bool", Field{Name: "n", Type: Bool, Min: 0}, "apply only to"},
		{"fractional min on an int", Field{Name: "n", Type: Int, Min: 0.5}, "whole numbers"},
		{"fractional max on an int", Field{Name: "n", Type: Int, Min: 1, Max: 9.5}, "whole numbers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validPlugin()
			p.Capabilities[0].Inputs = []Field{tt.field}
			err := p.Validate()
			if err == nil {
				t.Fatalf("%+v was accepted", tt.field)
			}
			if !strings.Contains(err.Error(), tt.wantSub) {
				t.Errorf("want an error mentioning %q, got %v", tt.wantSub, err)
			}
		})
	}
}

// The rule must not cost the bounds people actually write. Every numeric Go
// type Resolve reads is accepted, a single-sided bound is accepted, and equal
// bounds are a legal way to pin a value to one number.
func TestOrdinaryBoundsAreAccepted(t *testing.T) {
	fields := []Field{
		{Name: "n", Type: Int, Min: 1, Max: 65535},
		{Name: "n", Type: Int, Min: int64(1)},
		{Name: "n", Type: Float, Max: 1.0},
		{Name: "n", Type: Float, Min: 0.0, Max: 100.0},
		{Name: "n", Type: Int, Min: 5, Max: 5},
		{Name: "n", Type: String, Help: "no bounds at all"},
	}
	for _, f := range fields {
		p := validPlugin()
		p.Capabilities[0].Inputs = []Field{f}
		if err := p.Validate(); err != nil {
			t.Errorf("%+v was rejected: %v", f, err)
		}
	}
}

// Config on a Secret is refused, and the message names the alternative.
//
// Six problems close on this one rule. A config file is plaintext, read on
// every invocation with nobody watching; a Secret's default is published
// verbatim in the MCP tool schema; the TUI would draw an empty password box
// over a value that is already known; and for kv specifically the passphrase
// is resolved by machinery that needs a TTY and a person, which argument
// resolution has neither. Local is the path that already works.
func TestConfigIsRefusedOnASecretInput(t *testing.T) {
	err := Plugin{
		Name: "pg", Summary: "postgres", Capabilities: []Capability{{
			ID: "pg.query", Summary: "query", Safety: Read,
			Run:    func(context.Context, Request) (view.View, error) { return nil, nil },
			Inputs: []Field{{Name: "password", Type: Secret, Help: "p", Config: "password"}},
		}},
	}.Validate()
	if err == nil {
		t.Fatal("a Secret input was allowed to be filled from config")
	}
	if !strings.Contains(err.Error(), "Local") {
		t.Errorf("error = %v, want it to name the alternative", err)
	}
}

// CLI positional arity is computed from Required, so an input that config
// might or might not have satisfied changes what an argument count means.
func TestConfigIsRefusedOnAPositionalInput(t *testing.T) {
	err := Plugin{
		Name: "pg", Summary: "postgres", Capabilities: []Capability{{
			ID: "pg.query", Summary: "query", Safety: Read,
			Run:    func(context.Context, Request) (view.View, error) { return nil, nil },
			Inputs: []Field{{Name: "sql", Type: String, Help: "s", Positional: true, Config: "sql"}},
		}},
	}.Validate()
	if err == nil {
		t.Fatal("a positional input was allowed to be filled from config")
	}
}

// The command line takes the required arguments first, then the optional
// ones, and a list takes every argument after it — so a list has to be the
// last the command line takes. One with an argument after it loaded: the
// usage line showed the later slot, and nothing typed ever reached it.
func TestAListArgumentIsTheLastTheCommandLineTakes(t *testing.T) {
	names := []string{"a", "b"}
	for _, inputs := range [][]Field{
		{{Name: "a", Type: StringSlice, Required: true}, {Name: "b", Type: String}},
		{{Name: "b", Type: String}, {Name: "a", Type: StringSlice, Required: true}},
		{{Name: "a", Type: StringSlice}, {Name: "b", Type: String}},
		{{Name: "a", Type: StringSlice, Required: true}, {Name: "b", Type: String, Required: true}},
	} {
		c := capabilityWithArguments(inputs)
		if err := (Plugin{Name: "demo", Summary: "d", Capabilities: []Capability{c}}).Validate(); err == nil ||
			!strings.Contains(err.Error(), "takes every argument after it") {
			t.Errorf("%v: err = %v, want the list refused before the argument after it", argumentOrder(c), err)
		}
	}
	for _, inputs := range [][]Field{
		{{Name: "a", Type: String, Required: true}, {Name: "b", Type: StringSlice, Required: true}},
		{{Name: "a", Type: String, Required: true}, {Name: "b", Type: StringSlice}},
		{{Name: "b", Type: StringSlice}, {Name: "a", Type: String, Required: true}},
	} {
		c := capabilityWithArguments(inputs)
		if err := (Plugin{Name: "demo", Summary: "d", Capabilities: []Capability{c}}).Validate(); err != nil {
			t.Errorf("%v: %v", argumentOrder(c), err)
		}
	}
	// And the order itself: required before optional, each as declared.
	c := capabilityWithArguments([]Field{
		{Name: "b", Type: String}, {Name: "a", Type: String, Required: true}, {Name: "flag", Type: String},
	})
	c.Inputs[2].Positional = false
	if got := argumentOrder(c); !slices.Equal(got, names) {
		t.Errorf("Arguments = %v, want %v", got, names)
	}
}

func capabilityWithArguments(inputs []Field) Capability {
	for i := range inputs {
		inputs[i].Positional, inputs[i].Help = true, "h"
	}
	return Capability{ID: "demo.run", Summary: "run", Safety: Read, Inputs: inputs,
		Run: func(context.Context, Request) (view.View, error) { return nil, nil }}
}

func argumentOrder(c Capability) []string {
	var out []string
	for _, f := range c.Arguments() {
		out = append(out, f.Name)
	}
	return out
}

// The key grammar is closed: no leading dot, no empty segment, nothing that
// could be read as a filesystem path by whatever looks at it next.
func TestTheConfigKeyGrammarIsClosed(t *testing.T) {
	for _, key := range []string{".host", "host.", "a..b", "../../etc/passwd", "Host", "host name", "/host", ""} {
		if key == "" {
			continue // empty means "never", which is every input today
		}
		err := Plugin{
			Name: "pg", Summary: "postgres", Capabilities: []Capability{{
				ID: "pg.query", Summary: "query", Safety: Read,
				Run:    func(context.Context, Request) (view.View, error) { return nil, nil },
				Inputs: []Field{{Name: "host", Type: String, Help: "h", Config: key}},
			}},
		}.Validate()
		if err == nil {
			t.Errorf("config key %q was accepted", key)
		}
	}
	for _, key := range []string{"host", "tls.mode", "a.b.c", "pool-size"} {
		err := Plugin{
			Name: "pg", Summary: "postgres", Capabilities: []Capability{{
				ID: "pg.query", Summary: "query", Safety: Read,
				Run:    func(context.Context, Request) (view.View, error) { return nil, nil },
				Inputs: []Field{{Name: "host", Type: String, Help: "h", Config: key}},
			}},
		}.Validate()
		if err != nil {
			t.Errorf("config key %q was refused: %v", key, err)
		}
	}
}

// A need rta does not know is refused rather than ignored. Dropping it would
// leave a plugin declaring a requirement no surface can show and no operator
// can grant — which reads as "asked for and denied" and is really "never
// asked", the worst shape a permission can have.
func TestAnUnknownNeedIsRefused(t *testing.T) {
	p := Plugin{
		Name: "demo", Summary: "s",
		Needs:        []Need{"root"},
		Capabilities: []Capability{{ID: "demo.get", Summary: "g", Safety: Read}},
	}
	err := p.Validate()
	if err == nil {
		t.Fatal("a plugin declaring an unknown need registered")
	}
	if !strings.Contains(err.Error(), "kubeconfig") {
		t.Errorf("the refusal does not say what is accepted: %v", err)
	}
}

// A location asked for twice is asked for once, and saying so here is what
// keeps every count downstream honest: `rta plugin access add` would offer the
// operator one location on two rows, and an index manifest cannot carry the
// duplicate at all — so a plugin that registered with one would be a plugin
// nobody could publish.
func TestADuplicateNeedIsRefused(t *testing.T) {
	p := Plugin{
		Name: "demo", Summary: "s",
		Needs:        []Need{NeedKubeconfig, NeedKubeconfig},
		Capabilities: []Capability{{ID: "demo.get", Summary: "g", Safety: Read, Run: noop}},
	}
	err := p.Validate()
	if err == nil {
		t.Fatal("a plugin asking for one location twice registered")
	}
	if !strings.Contains(err.Error(), "duplicate need") {
		t.Errorf("the refusal does not name what is wrong: %v", err)
	}
}

// A declared program is printed as a sentence on the README, the install
// report and doctor, so each entry is held to what that sentence claims: a
// bare name $PATH can find, said once, and a setting only the operator sets.
// A setting an agent could fill would be a remote caller choosing what this
// machine executes, which is refused however the rest reads.
func TestADeclaredProgramIsABareNameTheOperatorAloneCanReplace(t *testing.T) {
	binary := func(local bool, config string) Field {
		return Field{Name: "binary", Type: String, Help: "the program", Local: local, Config: config}
	}
	declare := func(runs []Program, inputs ...Field) Plugin {
		return Plugin{
			Name: "demo", Summary: "s", Runs: runs,
			Capabilities: []Capability{{ID: "demo.get", Summary: "g", Safety: Read, Run: noop, Inputs: inputs}},
		}
	}
	cases := []struct {
		name string
		p    Plugin
		want string // "" registers; otherwise a fragment of the refusal
	}{
		{"a bare name", declare([]Program{{Name: "pg_dump"}, {Name: "mariadb-dump"}, {Name: "clang++"}}), ""},
		{"a setting the operator alone sets",
			declare([]Program{{Name: "terraform", Setting: "binary"}}, binary(true, "binary")), ""},
		{"a path", declare([]Program{{Name: "/usr/bin/pg_dump"}}), "bare name"},
		{"a relative path", declare([]Program{{Name: "bin/tool"}}), "bare name"},
		{"an option", declare([]Program{{Name: "-rf"}}), "bare name"},
		{"nothing", declare([]Program{{Name: ""}}), "bare name"},
		{"twice", declare([]Program{{Name: "kubectl"}, {Name: "kubectl"}}), "twice"},
		{"a setting an agent could fill",
			declare([]Program{{Name: "terraform", Setting: "binary"}}, binary(false, "binary")),
			"declare it Local"},
		{"a setting nothing reads",
			declare([]Program{{Name: "terraform", Setting: "binary"}}, binary(true, "")),
			"no input reads"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.p.Validate()
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.want != "" && err == nil:
				t.Fatal("registered")
			case tc.want != "" && !strings.Contains(err.Error(), tc.want):
				t.Errorf("the refusal does not say %q: %v", tc.want, err)
			}
		})
	}
}

// A renamed key is a config key on both sides, and not the same one twice:
// an entry the host could not read as a key would only ever mislead. A well
// formed one registers, whether or not its keys are declared, since that is
// wording the host checks where it uses it.
func TestARenamedKeyIsHeldToTheKeyGrammar(t *testing.T) {
	declare := func(renamed map[string]string) error {
		return Plugin{
			Name: "demo", Summary: "s", Renamed: renamed,
			Capabilities: []Capability{{ID: "demo.get", Summary: "g", Safety: Read, Run: noop}},
		}.Validate()
	}
	for _, bad := range []map[string]string{
		{"Old Key": "limit"}, {"size": "Limit"}, {"size": "size"}, {strings.Repeat("a", maxIdentifier+1): "limit"},
	} {
		if err := declare(bad); err == nil || !strings.Contains(err.Error(), "renamed key") {
			t.Errorf("%v: err = %v", bad, err)
		}
	}
	many := map[string]string{}
	for i := range maxRenamed + 1 {
		many[fmt.Sprintf("key%d", i)] = "limit"
	}
	if err := declare(many); err == nil || !strings.Contains(err.Error(), "renamed keys") {
		t.Errorf("%d entries: err = %v", len(many), err)
	}
	if err := declare(map[string]string{"sslmode": "tls", "query.size": "query.limit"}); err != nil {
		t.Errorf("a well-formed table was refused: %v", err)
	}
}

// And a known one passes, so the check is a filter rather than a wall.
func TestADeclaredNeedIsAccepted(t *testing.T) {
	p := Plugin{
		Name: "demo", Summary: "s",
		Needs:        []Need{NeedKubeconfig},
		Capabilities: []Capability{{ID: "demo.get", Summary: "g", Safety: Read, Run: noop}},
	}
	if err := p.Validate(); err != nil {
		t.Errorf("a plugin declaring a known need was refused: %v", err)
	}
}

// The two ways a reveal is admitted: behind a grant that names the record, or
// for the person at the terminal alone.
func TestARevealIsAdmittedBehindAScopedGrantOrForAPersonAlone(t *testing.T) {
	scoped := validPlugin()
	scoped.Capabilities[1] = Capability{
		ID: "demo.item.get", Summary: "reveal one item", Safety: Write, Run: noop,
		Reveals: true, NeedsGrant: true, Scope: "key",
		Inputs: []Field{{Name: "key", Type: String, Help: "the key", Required: true, Positional: true}},
	}
	if err := scoped.Validate(); err != nil {
		t.Errorf("a reveal behind a scoped grant was refused: %v", err)
	}

	human := validPlugin()
	human.Capabilities[1] = Capability{
		ID: "demo.item.copy", Summary: "copy one item", Safety: Write, Run: noop,
		Reveals: true, HumanOnly: true,
	}
	if err := human.Validate(); err != nil {
		t.Errorf("a reveal only a person can reach was refused: %v", err)
	}
}

func TestKeywordsAreAcceptedAsWords(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].Keywords = []string{"todo", "ssl", "to-do", "ipv6"}
	if err := p.Validate(); err != nil {
		t.Errorf("search words were refused: %v", err)
	}
}

func TestShortFlagsAreAcceptedAsLetters(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].Inputs = []Field{
		{Name: "limit", Type: Int, Short: "n"}, {Name: "decode", Type: Bool, Short: "d"},
		{Name: "tags", Type: StringSlice, Short: "T"}, {Name: "verbose", Type: Bool, Short: "v"},
	}
	if err := p.Validate(); err != nil {
		t.Errorf("one-letter flags were refused: %v", err)
	}
}

func TestReservedShortsAreTheHostsAndSorted(t *testing.T) {
	got := ReservedShorts()
	if !slices.IsSorted(got) || !slices.Equal(got, []string{"h", "o", "y"}) {
		t.Errorf("ReservedShorts() = %q", got)
	}
}

// What an agent is shown after the summary is chosen in one place.
func TestAgentTextIsWhatAnAgentReadsInPlaceOfTheDescription(t *testing.T) {
	both := Capability{Description: "for a person: raise --limit for more", Agent: "lists items; limit caps the rows"}
	if got := both.AgentText(); got != both.Agent {
		t.Errorf("AgentText() = %q, want the agent text", got)
	}
	plain := Capability{Description: "serves both readers"}
	if got := plain.AgentText(); got != plain.Description {
		t.Errorf("AgentText() = %q, want the description when no agent text is declared", got)
	}
	p := validPlugin()
	p.Capabilities[0].Agent = both.Agent
	if err := p.Validate(); err != nil {
		t.Errorf("a capability with agent text was refused: %v", err)
	}
}

// A required flag is no identity a row stands in for, so a bare action onto a
// target that needs one stranded it in a validation error — unless the action
// seeds it from the column, or the page's key, Seed names: a qdrant
// collection's page takes the collection as a flag, and enter on a row of the
// list names it. What a row cannot fill stays refused: a flag Seed leaves
// out, a Local one, which is the operator's to give, and a list, which no
// cell is read into.
func TestABareActionMayCarryARequiredFlagItSeeds(t *testing.T) {
	withFlag := func(f Field, seed map[string]string, src ActionSource) Plugin {
		p := actionable()
		p.Capabilities[1].Inputs = append(p.Capabilities[1].Inputs, f)
		p.Capabilities[0].Actions[0].Seed = seed
		p.Capabilities[0].Actions[0].Source = src
		if src == ActionSelf {
			p.Capabilities[0].Actions[0].Key = "o"
		}
		return p
	}
	flag := Field{Name: "format", Type: String, Help: "f", Required: true}
	for _, src := range []ActionSource{ActionRow, ActionSelf} {
		if err := withFlag(flag, map[string]string{"format": "Format"}, src).Validate(); err != nil {
			t.Errorf("a bare %s action seeding the required flag was refused: %v", src, err)
		}
	}
	local, list := flag, flag
	local.Local = true
	list.Type = StringSlice
	for name, p := range map[string]Plugin{
		"a flag Seed leaves out": withFlag(flag, map[string]string{"id": "ID"}, ActionRow),
		"a Local flag":           withFlag(local, map[string]string{"format": "Format"}, ActionRow),
		"a list flag":            withFlag(list, map[string]string{"format": "Format"}, ActionRow),
	} {
		if err := p.Validate(); err == nil || !strings.Contains(err.Error(), `requires "format"`) {
			t.Errorf("%s: %v, want the bare action refused for format", name, err)
		}
	}
}

// A key can say that the input its target takes by its place is not on the row:
// a commit's row opens the patch of the whole commit, and the target's place is
// the file to narrow it to, which the row's first column filled where nothing was
// said, with the commit. It says so of that input alone, the one a row fills
// unasked, and only where the call can be made without it.
func TestASeedCanSayThatTheRowDoesNotHoldTheInput(t *testing.T) {
	withSeed := func(change func(*Action)) error {
		p := actionable()
		add := &p.Capabilities[2]
		add.Inputs = append(add.Inputs, Field{Name: "note", Type: String, Help: "a note"})
		a := &p.Capabilities[0].Actions[3]
		a.Seed = map[string]string{"title": NoColumn}
		change(a)
		return p.Validate()
	}
	if err := withSeed(func(*Action) {}); err != nil {
		t.Errorf("a key that leaves the optional title alone was refused: %v", err)
	}
	for name, change := range map[string]func(*Action){
		"a target that needs it":      func(a *Action) { a.Target, a.Seed = "demo.item.rm", map[string]string{"id": NoColumn} },
		"a key that runs at once":     func(a *Action) { a.Bare = true },
		"a key that asks in one line": func(a *Action) { a.Confirm = true },
		"a key on the record's page":  func(a *Action) { a.Source = ActionSelf },
		"an input no row fills":       func(a *Action) { a.Seed = map[string]string{"note": NoColumn} },
	} {
		if err := withSeed(change); err == nil || !strings.Contains(err.Error(), "from no column") {
			t.Errorf("%s: %v, want the seed refused", name, err)
		}
	}
}

// What a page was read with goes along with its keys, so a key can say that one of those
// inputs is about the list and not about what the row opens. Only of an input that would
// have gone along, and that the target can do without.
func TestASeedCanLeaveAnInputWithThePage(t *testing.T) {
	left := func(change func(page, target *Capability, a *Action)) error {
		p := boxed()
		page, target := &p.Capabilities[0], &p.Capabilities[2]
		page.Actions[0].Seed["prefix"] = NoColumn
		change(page, target, &page.Actions[0])
		return p.Validate()
	}
	for name, change := range map[string]func(page, target *Capability, a *Action){
		"a key that runs at once": func(*Capability, *Capability, *Action) {},
		"one that opens its form": func(_, _ *Capability, a *Action) { a.Bare = false },
	} {
		if err := left(change); err != nil {
			t.Errorf("%s was refused for leaving an input of the page: %v", name, err)
		}
	}
	for name, change := range map[string]func(page, target *Capability, a *Action){
		"one the target needs":    func(_, target *Capability, a *Action) { target.Inputs[2].Required, a.Bare = true, false },
		"one of another type":     func(_, target *Capability, _ *Action) { target.Inputs[2].Type = Int },
		"one the page has not":    func(page, _ *Capability, _ *Action) { page.Inputs[1].Name = "other" },
		"a key on nothing it has": func(_, _ *Capability, a *Action) { a.Key, a.Source = "o", ActionSelf; delete(a.Seed, "file") },
	} {
		if err := left(change); err == nil || !strings.Contains(err.Error(), `seeds "prefix" from no column`) {
			t.Errorf("%s: %v, want the seed refused", name, err)
		}
	}
}

// Two bad seeds were reported in the order Go walks a map, so loading the
// same plugin twice could name either: an author fixing one saw the other
// on the next run and could not tell whether the fix had taken.
func TestValidateNamesTheSameBadSeedEveryTime(t *testing.T) {
	p := actionable()
	p.Capabilities[0].Actions[3].Seed = map[string]string{"zeta": "Z", "alpha": "A", "mid": "M"}
	for range 12 {
		err := p.Validate()
		if err == nil || !strings.Contains(err.Error(), "seeds \"alpha\"") {
			t.Fatalf("Validate said %v, want the first bad seed by name, alpha", err)
		}
	}
}
