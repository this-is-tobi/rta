package tui

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Carrying on from the result on screen.
//
// One property: a form that continues from a result opens showing what that
// result was produced with. `e` means edit, not type it all again — and a row
// action acts on the listing it was pressed in, not on that capability's
// declared defaults.

// storePlugin is a listing and a removal over the same store, the shape every
// row action in the app has: `list` names where to look, `rm` acts on one row
// and needs to be told the same where.
func storePlugin() plugin.Plugin {
	run := func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{
			Columns: []view.Column{{Name: "Name"}},
			Rows:    [][]string{{"one"}, {"two"}},
		}, nil
	}
	where := plugin.Field{Name: "bucket", Type: plugin.String,
		Help: "which store to work in — empty means the default one"}
	return plugin.Plugin{
		Name: "store", Summary: "a store with a listing and a removal",
		Capabilities: []plugin.Capability{
			{ID: "store.list", Summary: "list", Safety: plugin.Read,
				Inputs: []plugin.Field{where,
					{Name: "prefix", Type: plugin.String, Help: "only names under this"}},
				Run: run},
			{ID: "store.rm", Summary: "remove", Safety: plugin.Destructive,
				Inputs: []plugin.Field{
					{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "what to remove"},
					where},
				Run: run},
		},
	}
}

// remoteStorePlugin is storePlugin with the shape the lock, grant and agent
// listings actually have: an input that aims the call at another machine, a
// passphrase only read beside it, and a removal that is Write rather than
// Destructive — so nothing but the form stands between a keypress and the
// write, which is what made the aim worth carrying.
func remoteStorePlugin() plugin.Plugin {
	run := func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{
			Columns: []view.Column{{Name: "Name"}},
			Rows:    [][]string{{"one"}, {"two"}},
		}, nil
	}
	where := plugin.Field{Name: "bucket", Type: plugin.String, Help: "which store"}
	server := plugin.Field{Name: "server", Type: plugin.String, Local: true, Remote: true,
		Help: "read this remote server's state"}
	pass := plugin.Field{Name: "passphrase", Type: plugin.Secret, With: "server",
		Help: "the key that signs a request to server"}
	return plugin.Plugin{
		Name: "store", Summary: "a store that can be read over the wire",
		Capabilities: []plugin.Capability{
			{ID: "store.list", Summary: "list", Safety: plugin.Read,
				Inputs: []plugin.Field{where, server, pass}, Run: run},
			{ID: "store.rm", Summary: "remove", Safety: plugin.Write,
				Inputs: []plugin.Field{
					{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "what to remove"},
					where, server, pass},
				Run: run},
		},
	}
}

func remoteStoreModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(remoteStorePlugin()); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 100, 40
	return m
}

func storeModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(storePlugin()); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 100, 40
	return m
}

// `e` on a result opens the boxes on what that result was produced with.
//
// Reported plainly: editing the inputs of an `s3 object list` lost the bucket,
// so the operator retyped it every time. "Edit inputs" that opens on the
// declared defaults is not editing.
func TestEditingAResultKeepsWhatItWasRunWith(t *testing.T) {
	m := storeModel(t)
	list, _ := m.reg.Capability("store.list")
	m.current = list
	m.lastValues = map[string]any{"bucket": "mine", "prefix": "photos/", "detail": true}

	model, _ := m.startForm(list, m.lastValues)
	next := model.(Model)
	if next.form == nil {
		t.Fatal("no form opened")
	}
	if got := *next.form.bindings["bucket"]; got != "mine" {
		t.Errorf("bucket box = %q, want the one this result came from", got)
	}
	if got := *next.form.bindings["prefix"]; got != "photos/" {
		t.Errorf("prefix box = %q, want the one this result came from", got)
	}
	// And the half no field can ask about still travels beside them.
	if got := next.form.values()["detail"]; got != true {
		t.Errorf("detail = %v, want the toggle carried through the form", got)
	}
}

// A row action carries the listing's own inputs into the form it opens.
//
// This is the sharper half, because it is silent and destructive. `net hosts
// list --file ./container/hosts` then `x` on a row opened a removal form whose
// `file` box was empty — and empty means the system hosts file. The screen said
// container, the action would have edited the machine.
func TestARowActionActsOnTheListingItWasPressedIn(t *testing.T) {
	m := storeModel(t)
	list, _ := m.reg.Capability("store.list")
	rm, _ := m.reg.Capability("store.rm")
	m.current = list
	m.lastValues = map[string]any{"bucket": "mine", "prefix": "photos/"}
	m.row = 1

	tbl := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}, {"two"}}}
	model, _ := m.runAction(capAction{key: "x", label: "remove", cap: rm, from: m.current.ID, src: srcRow}, rowCursor{table: tbl, row: m.row})
	next := model.(Model)
	if next.form == nil {
		t.Fatal("a destructive row action did not open a form")
	}
	if got := *next.form.bindings["bucket"]; got != "mine" {
		t.Errorf("bucket box = %q — the removal would have gone somewhere else than the listing", got)
	}
	// The row's own identity still wins, and is not asked about again.
	if got := next.form.values()["name"]; got != "two" {
		t.Errorf("name = %v, want the row under the cursor", got)
	}
	// An input the removal does not declare is not smuggled in.
	if _, carried := next.form.values()["prefix"]; carried {
		t.Error("an input store.rm does not declare was carried into its request")
	}
}

// The same bug one layer up: not the wrong bucket, the wrong machine.
//
// `lock list --server prod` shows prod's locks. hereOnly dropped `server` and
// the passphrase bound to it from the lock.rm a row action opens, and both of
// lock.rm's remaining inputs come off the row — so fieldsAfter was empty, and
// lock.rm is Write rather than Destructive, so `x` ran a local `lock rm` on
// one keypress against a principal the remote server had named. grant.revoke
// off grant.list and agent.approve/deny off agent.pending are the same shape.
//
// Two halves to the fix, and this asserts both: the aim travels, so the call
// stays pointed at the machine whose rows are on screen; the passphrase does
// not, so the form opens instead of a secret typed to read a list silently
// authorising a write.
func TestARowActionFromARemoteListingKeepsItsAim(t *testing.T) {
	m := remoteStoreModel(t)
	list, _ := m.reg.Capability("store.list")
	rm, _ := m.reg.Capability("store.rm")
	m.current = list
	m.lastValues = map[string]any{"server": "prod", "passphrase": "typed-to-read", "bucket": "mine"}
	m.row = 0

	tbl := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}}}
	model, _ := m.runAction(capAction{key: "x", label: "remove", cap: rm, from: m.current.ID, src: srcRow}, rowCursor{table: tbl, row: m.row})
	next := model.(Model)
	if next.form == nil {
		t.Fatal("x on another machine's listing ran without a form — the passphrase must be asked for")
	}
	// No box for the server, because it is already answered — carried from
	// the listing rather than asked again, which is the aim travelling.
	if got := next.form.values()["server"]; got != "prod" {
		t.Errorf("server = %v, want prod — the write must stay aimed at the listing's machine", got)
	}
	// A box for the passphrase, empty: the form opened *because* of it.
	bound, asked := next.form.bindings["passphrase"]
	if !asked {
		t.Fatal("the passphrase was not asked for — a signed write must be authorised, not inferred")
	}
	if *bound != "" {
		t.Errorf("passphrase box = %q, want empty — a secret typed to read a list is not authority to write", *bound)
	}
}

// And a listing of this machine's own state keeps hereOnly's shape: no box
// for a server nobody named.
func TestARowActionFromALocalListingAsksForNoServer(t *testing.T) {
	m := remoteStoreModel(t)
	list, _ := m.reg.Capability("store.list")
	rm, _ := m.reg.Capability("store.rm")
	m.current = list
	m.lastValues = map[string]any{"bucket": "mine"}
	m.row = 0

	tbl := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}}}
	model, _ := m.runAction(capAction{key: "x", label: "remove", cap: rm, from: m.current.ID, src: srcRow}, rowCursor{table: tbl, row: m.row})
	next := model.(Model)
	if next.form != nil {
		if _, asked := next.form.bindings["server"]; asked {
			t.Error("a local listing's row action grew a box for a server nobody named")
		}
	}
}

// Nothing is carried between plugins. An input of the same name in another
// namespace is a different thing, and guessing would pre-fill a destructive
// form with somebody else's value.
func TestNothingIsCarriedAcrossPlugins(t *testing.T) {
	m := storeModel(t)
	rm, _ := m.reg.Capability("store.rm")
	m.current = plugin.Capability{ID: "other.list", Summary: "elsewhere"}
	m.lastValues = map[string]any{"bucket": "somebody-elses"}

	if got := m.continuing(rm); len(got) != 0 {
		t.Errorf("carried %v across a namespace boundary", got)
	}
}

// A value somebody typed survives a re-edit even when it matches what the
// environment would have supplied.
//
// The drop rule exists so an untouched box does not pin the call to an
// environment the picker has moved away from. It must not reach a value the
// person gave: on the second run that would take a deliberate --host away and
// quietly send the call back to the profile's.
func TestATypedValueSurvivesAReEditEvenWhenItMatchesTheEnvironment(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	switchOn(t, &m, "staging")
	c := dbPlugin().Capabilities[0]

	// The operator typed staging's own host explicitly last run.
	prev := map[string]any{"host": "staging.internal"}
	model, _ := m.startForm(c, prev)
	next := model.(Model)
	if got := *next.form.bindings["host"]; got != "staging.internal" {
		t.Fatalf("host box = %q", got)
	}
	if next.form.derived["host"] {
		t.Error("a value the caller already had is marked as a display")
	}
	if got := next.form.values()["host"]; got != "staging.internal" {
		t.Errorf("host = %v — a value somebody typed was dropped as a display", got)
	}
}

// And the environment's own contribution is still treated as a display.
func TestTheEnvironmentsOwnContributionIsStillADisplay(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	switchOn(t, &m, "staging")
	c := dbPlugin().Capabilities[0]

	model, _ := m.startForm(c, nil)
	next := model.(Model)
	if !next.form.derived["host"] {
		t.Fatal("the environment's value is not marked as a display")
	}
	if _, answered := next.form.values()["host"]; answered {
		t.Error("an untouched environment value came back as an answer")
	}
}

// A row seeds every input it shows a column for, not only the identity: a
// grant row carries its record, agent and profile, and `x` on one of two
// note.rm rows used to revoke both because only the target seeded.
func TestARowSeedsEveryInputItShowsAColumnFor(t *testing.T) {
	m := storeModel(t)
	revoke := plugin.Capability{
		ID: "demo.revoke", Summary: "revoke", Safety: plugin.Destructive,
		Inputs: []plugin.Field{
			{Name: "target", Type: plugin.String, Positional: true},
			{Name: "scope", Type: plugin.String, Positional: true},
			{Name: "agent", Type: plugin.String},
			{Name: "profile", Type: plugin.String},
			{Name: "all", Type: plugin.Bool},
		},
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}
	m.row = 1
	tbl := view.Table{
		Columns: []view.Column{{Name: "Target"}, {Name: "Agent"}, {Name: "Record"}, {Name: "Profile"}},
		Rows:    [][]string{{"note.rm", "claude", "1", "—"}, {"note.rm", "cursor", "2", "—"}},
	}
	model, _ := m.runAction(capAction{key: "x", label: "revoke", cap: revoke, from: m.current.ID, src: srcRow}, rowCursor{table: tbl, row: m.row})
	next := model.(Model)
	if next.form == nil {
		t.Fatal("a destructive row action did not open a form")
	}
	got := next.form.values()
	if got["target"] != "note.rm" || got["scope"] != "2" || got["agent"] != "cursor" {
		t.Errorf("seeded %v, want the row's target, record (as scope) and agent", got)
	}
	if v, ok := got["profile"]; ok && v != "" {
		t.Errorf("an em dash seeded profile = %v", v)
	}
}

// connPlugin is a list, a record's page and a change to a record on one
// server, the shape of every plugin that reaches one: a url only a person may
// give, which the configuration fills when nobody does, and with credential a
// token the environment can supply. Each also takes a limit and an `all`,
// which are questions about the list and not about where it was read.
func connPlugin(credential bool) plugin.Plugin {
	run := func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}, {"two"}}}, nil
	}
	inputs := func(own ...plugin.Field) []plugin.Field {
		out := append(own, plugin.Field{Name: "url", Type: plugin.String, Config: "url", Local: true, Help: "which server"})
		if credential {
			out = append(out, plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
				Help: "the server's credential"})
		}
		return append(out,
			plugin.Field{Name: "limit", Type: plugin.Int, Help: "how many rows"},
			plugin.Field{Name: "all", Type: plugin.Bool, Help: "every row, the retired ones too"})
	}
	name := plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "which record"}
	return plugin.Plugin{
		Name: "conn", Summary: "a list, a record's page and a change on one server",
		Capabilities: []plugin.Capability{
			{ID: "conn.list", Summary: "list", Safety: plugin.Read, Inputs: inputs(), Run: run},
			{ID: "conn.show", Summary: "show", Safety: plugin.Read, Inputs: inputs(name), Run: run},
			{ID: "conn.touch", Summary: "touch", Safety: plugin.Write, Inputs: inputs(name), Run: run},
		},
	}
}

// connListing is a model showing conn.list, run with values.
func connListing(t *testing.T, credential bool, values map[string]any) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(connPlugin(credential)); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 100, 40
	m.current, _ = reg.Capability("conn.list")
	m.lastValues = values
	return m
}

// openRow presses a row action onto conn.show on the list's first row: bare,
// the way a list opens its rows' own page, or not, the way any other read off
// a row opens.
func openRow(m Model, bare bool) Model {
	return pressOnRow(m, "conn.show", bare)
}

// pressOnRow presses a row action onto target on the list's first row.
func pressOnRow(m Model, target string, bare bool) Model {
	c, _ := m.reg.Capability(target)
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}}}
	model, _ := m.runAction(capAction{key: "enter", label: "act", cap: c, from: m.current.ID, src: srcRow, bare: bare},
		rowCursor{table: tbl})
	return model.(Model)
}

// A row opens on the server its list was read from.
//
// A list read from a url typed into its form, rather than the one the
// configuration names, opened its rows on the configured server: a bare action
// ran on what the row held and nothing else, and the configuration filled the
// rest. The page that came up was the record of the same name on another
// server, under a title that does not say which.
func TestARowOpensOnTheServerItsListWasReadFrom(t *testing.T) {
	next := openRow(connListing(t, false, map[string]any{"url": "https://b.example"}), true)
	if next.form != nil {
		t.Fatal("a bare row action opened a form")
	}
	if got := next.lastValues["url"]; got != "https://b.example" {
		t.Errorf("the row's page ran with url %v, want the list's https://b.example", got)
	}
	if got := next.lastValues["name"]; got != "one" {
		t.Errorf("name = %v, want the row's", got)
	}
}

// The same for a read off a row that is not bare and has nothing left to ask:
// it runs at once (quick.go), and it too ran on what the row held, so on the
// configured server.
func TestARowReadThatRunsAtOnceStaysOnItsListsServer(t *testing.T) {
	next := openRow(connListing(t, false, map[string]any{"url": "https://b.example"}), false)
	if next.form != nil {
		t.Fatal("a read with nothing left to ask opened a form")
	}
	if got := next.lastValues["url"]; got != "https://b.example" {
		t.Errorf("the row's page ran with url %v, want the list's https://b.example", got)
	}
}

// The connection travels, and what the list was asked does not. A limit or a
// switch such as `all` is a question about the list, and a page that took them
// would answer another one: `all` is the input that must never ride along
// unseen.
func TestAQuestionAboutTheListDoesNotTravelToItsRow(t *testing.T) {
	next := openRow(connListing(t, false, map[string]any{"url": "https://b.example", "limit": 5, "all": true}), true)
	if got := next.lastValues["url"]; got != "https://b.example" {
		t.Errorf("url = %v, want the list's", got)
	}
	for _, name := range []string{"limit", "all"} {
		if v, carried := next.lastValues[name]; carried {
			t.Errorf("%s = %v travelled from the list to its row's page", name, v)
		}
	}
}

// A list nobody aimed has nothing to carry: its rows read the configuration,
// as the list did. An empty value is no aim either, and an empty credential no
// credential to carry or ask for.
func TestARowOfAListNobodyAimedReadsTheConfiguration(t *testing.T) {
	for _, values := range []map[string]any{{}, {"url": "", "token": ""}} {
		next := openRow(connListing(t, true, values), true)
		if next.form != nil {
			t.Errorf("a list given %v opened its row's form", values)
		}
		if v, carried := next.lastValues["url"]; carried {
			t.Errorf("url = %q, from a list given %v", v, values)
		}
	}
}

// A read off a row of a list given a credential takes it with the server: the
// list's own connection again. The server alone would send the credential the
// environment supplies to the server that was typed, a call the list never
// made; asking again would be a form holding nothing but the box the person
// filled one screen ago.
func TestARowReadTakesTheCredentialWithTheServer(t *testing.T) {
	for _, bare := range []bool{true, false} {
		next := openRow(connListing(t, true, map[string]any{"url": "https://b.example", "token": "typed-for-b"}), bare)
		if next.form != nil {
			t.Fatalf("bare %v: the read opened a form", bare)
		}
		if got := next.lastValues["url"]; got != "https://b.example" {
			t.Errorf("bare %v: url = %v, want the list's https://b.example", bare, got)
		}
		if got := next.lastValues["token"]; got != "typed-for-b" {
			t.Errorf("bare %v: the read ran without the credential its list was read with", bare)
		}
	}
}

// A write is not a read: a credential typed to read a list is not authority
// for a change, which is the passphrase's rule for a write to another server.
// It opens on its form, the server in its box and the credential typed for
// the list nowhere in it, and what the form sends is what the person answers.
func TestAWriteOffARowAsksForTheCredentialItsListWasGiven(t *testing.T) {
	next := pressOnRow(connListing(t, true, map[string]any{"url": "https://b.example", "token": "typed-for-b"}),
		"conn.touch", true)
	if next.form == nil {
		t.Fatal("a write ran on a credential typed to read its list")
	}
	if box, shown := next.form.bindings["url"]; !shown {
		t.Error("no url box, want the list's server where the person can read it")
	} else if *box != "https://b.example" {
		t.Errorf("url box holds %q, want the list's https://b.example", *box)
	}
	if box, asked := next.form.bindings["token"]; !asked {
		t.Error("no token box, want the credential asked for")
	} else if *box == "typed-for-b" {
		t.Error("the token box holds the credential typed for the list")
	}
	if got := next.form.values()["url"]; got != "https://b.example" {
		t.Errorf("the form would send url %v, want the list's https://b.example", got)
	}
}

// Without a credential the write goes where the list was read, as a read
// does: what the environment supplies follows the server here exactly as it
// did for the list.
func TestAWriteOffARowOfAnAimedListGoesToItsServer(t *testing.T) {
	next := pressOnRow(connListing(t, true, map[string]any{"url": "https://b.example"}), "conn.touch", true)
	if next.form != nil {
		t.Fatal("a bare write given no credential opened a form")
	}
	if got := next.lastValues["url"]; got != "https://b.example" {
		t.Errorf("the write ran with url %v, want the list's https://b.example", got)
	}
}

// What the action already holds stays its own: a key the row seeded, the
// store session's answer or the aim is neither replaced by what the list was
// given nor asked for again. Nothing seeds a connection input from a row
// today, and no rule stops a declaration from making one a row's key.
func TestTheActionsOwnValueIsNotReplacedByItsListsConnection(t *testing.T) {
	show := connPlugin(true).Capabilities[1]
	given, credential := connectionGiven(show,
		map[string]any{"url": "https://b.example", "token": "typed-for-b"},
		map[string]any{"url": "https://row.example", "token": "held"})
	if len(given) != 0 || credential {
		t.Errorf("given %v, credential %v, want nothing carried over what the action holds", given, credential)
	}
}
