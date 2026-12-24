package tui

import (
	"context"
	"maps"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// shopRegistry declares shop.list, a page of rows read with inputs of every kind, and
// what its keys open: shop.show at once (enter), shop.look at once for having nothing to
// ask (i), off the row or as the record the page is about (o), shop.sum off nothing (s),
// and shop.ping, a write that runs at once (p). Each takes what the page takes, but for
// `state`, which is of another type on what a row opens. shop.look and shop.sum take no
// secret, which would have them ask.
func shopRegistry(t *testing.T, page view.View) *registry.Registry {
	t.Helper()
	run := func(v view.View) plugin.Handler {
		return func(context.Context, plugin.Request) (view.View, error) { return v, nil }
	}
	shared := func(state plugin.FieldType, own ...plugin.Field) []plugin.Field {
		return append(own,
			plugin.Field{Name: "namespace", Type: plugin.String, Config: "namespace", Help: "where to look"},
			plugin.Field{Name: "labels", Type: plugin.StringSlice, Help: "what they carry"},
			plugin.Field{Name: "revision", Type: plugin.Int, Help: "which revision"},
			plugin.Field{Name: "recursive", Type: plugin.Bool, Help: "the ones beneath too"},
			plugin.Field{Name: "everywhere", Type: plugin.Bool, Widens: "namespace", Help: "every namespace"},
			plugin.Field{Name: "state", Type: state, Help: "in which state"},
			plugin.Field{Name: "home", Type: plugin.Path, Local: true, Help: "a folder of this machine"},
			plugin.Field{Name: "token", Type: plugin.String, Help: "where to go on from"},
			plugin.Field{Name: "limit", Type: plugin.Int, Help: "how many"},
			plugin.Field{Name: "since", Type: plugin.String, Help: "from when"},
			plugin.Field{Name: "all", Type: plugin.Bool, Help: "the closed ones too"},
		)
	}
	name := plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "which one"}
	proof := plugin.Field{Name: "proof", Type: plugin.Secret, Help: "what proves it"}
	onRow := func(key, target string, bare bool) plugin.Action {
		return plugin.Action{Key: key, Label: "act", Target: target, Source: plugin.ActionRow, Bare: bare}
	}
	sum := []plugin.Action{{Key: "s", Label: "sum", Target: "shop.sum"}}
	own := plugin.Action{Key: "o", Label: "own", Target: "shop.look", Source: plugin.ActionSelf, Seed: map[string]string{"name": "Name"}}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "shop", Summary: "shop", Capabilities: []plugin.Capability{
		{ID: "shop.list", Summary: "list", Safety: plugin.Read, Idempotent: true, Run: run(page),
			Inputs:  shared(plugin.String, proof, plugin.Field{Name: "name", Type: plugin.String, Help: "only the ones called so"}),
			Actions: append([]plugin.Action{onRow("enter", "shop.show", true), onRow("i", "shop.look", false), onRow("p", "shop.ping", true), own}, sum...)},
		{ID: "shop.show", Summary: "show", Safety: plugin.Read, Idempotent: true, Inputs: shared(plugin.StringSlice, name, proof),
			Actions: sum, Run: run(view.Text{Body: "shown"})},
		{ID: "shop.look", Summary: "look", Safety: plugin.Read, Idempotent: true, Inputs: shared(plugin.StringSlice, name), Run: run(view.Text{Body: "seen"})},
		{ID: "shop.ping", Summary: "ping", Safety: plugin.Write, Inputs: shared(plugin.StringSlice, name), Run: run(view.Text{Body: "pinged"})},
		{ID: "shop.sum", Summary: "sum", Safety: plugin.Read, Idempotent: true, Inputs: shared(plugin.String), Run: run(view.Text{Body: "summed"})},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func shopRows(columns []view.Column, row ...string) view.Table {
	return view.Table{Columns: columns, Rows: [][]string{row}, Total: 1}
}

var justNames = shopRows([]view.Column{{Name: "Name"}}, "web")

// ranWith is what the at-once run of key was given, less the record it is about, and
// whether it opened its form instead.
func ranWith(t *testing.T, m Model, key string) (map[string]any, bool) {
	t.Helper()
	if key == "enter" {
		m = pressAll(t, m, keyEnter)
	} else {
		m = press(t, m, key)
	}
	if m.mode == modeForm {
		return nil, true
	}
	if m.mode != modeRunning {
		t.Fatalf("%s left mode %v and said %q", key, m.mode, m.flashBad)
	}
	out := maps.Clone(m.lastValues)
	delete(out, "name")
	return out, false
}

// A page read in one namespace opened its rows in another, whichever the configuration
// or the service had for a call that names none: the key that opens a row at once had the
// row and the connection, and nothing else the page was read with.
func TestAKeyThatRunsAtOnceTakesWhatItsPageWasReadWith(t *testing.T) {
	given := map[string]any{"namespace": "prod", "labels": []string{"a", "b"}, "revision": 3, "recursive": true}
	for _, key := range []string{"enter", "i", "s"} {
		m := listingOf(t, shopRegistry(t, justNames), "shop.list", given, nil)
		got, formed := ranWith(t, m, key)
		if formed || !maps.EqualFunc(got, given, func(a, b any) bool { return seedString(a) == seedString(b) }) {
			t.Errorf("%s ran with %v (a form: %v), want what the page was read with, %v", key, got, formed, given)
		}
	}
}

// What the page was asked and the record was not stays with the page, and so does what a
// person gave for one call.
func TestAKeyThatRunsAtOnceLeavesTheQuestionOfThePage(t *testing.T) {
	for name, v := range map[string]any{
		"limit": 5, "since": "2h", "all": true, // how much of a list it is
		"everywhere": true,       // reads past the namespace the row is in
		"state":      "open",     // a list of them, for the target
		"proof":      "typed-in", // a secret, typed for this call
	} {
		for _, key := range []string{"enter", "i"} {
			m := listingOf(t, shopRegistry(t, justNames), "shop.list", map[string]any{name: v}, nil)
			got, formed := ranWith(t, m, key)
			if formed && key == "enter" {
				t.Errorf("%s given to the page stopped a bare %s on its form", name, key)
			}
			if _, went := got[name]; went {
				t.Errorf("%s = %v went along with %s", name, v, key)
			}
		}
	}
}

// The input a table says takes its next page is a place in that list, whatever the
// capability calls it, and in a list of a page as in one that is the whole answer.
func TestThePlaceInAListDoesNotGoAlong(t *testing.T) {
	paged := justNames
	paged.Page = &view.Cursor{Next: "def", Input: "token"}
	given := map[string]any{"token": "abc", "namespace": "prod"}
	for name, c := range map[string]struct {
		page view.View
		want any
	}{
		"a list with a next page": {paged, nil},
		"a page of such a list":   {view.Sections{Items: []view.Section{{ID: "rows", Title: "rows", View: paged}}}, nil},
		"a list with none":        {justNames, "abc"},
	} {
		got, _ := ranWith(t, listingOf(t, shopRegistry(t, c.page), "shop.list", given, nil), "enter")
		if got["token"] != c.want || got["namespace"] != "prod" {
			t.Errorf("%s: enter ran with %v, want token %v and the namespace", name, got, c.want)
		}
	}
}

// The row is the record, so what it says of an input is what the call takes, and a dash
// says none: a page of one namespace is no reason to look there for a row of no namespace.
func TestWhatTheRowSaysIsNotReplacedByWhatThePageWasReadWith(t *testing.T) {
	columns := []view.Column{{Name: "Name"}, {Name: "Namespace"}}
	for cell, want := range map[string]any{"shop": "shop", "—": nil, "": nil} {
		for _, key := range []string{"enter", "i"} {
			m := listingOf(t, shopRegistry(t, shopRows(columns, "web", cell)), "shop.list", map[string]any{"namespace": "prod"}, nil)
			if got, _ := ranWith(t, m, key); got["namespace"] != want {
				t.Errorf("%s on a row whose namespace is %q ran with %v, want %v", key, cell, got["namespace"], want)
			}
		}
	}
	// Nor in a form, whose box of it is empty where the row has none, and the page's where
	// the row has no column for it. The input only a person gives is what opens the form.
	for _, tc := range []struct {
		page view.Table
		want string
	}{{shopRows(columns, "web", "shop"), "shop"}, {shopRows(columns, "web", "—"), ""}, {justNames, "prod"}} {
		m := press(t, listingOf(t, shopRegistry(t, tc.page), "shop.list", map[string]any{"namespace": "prod", "home": "/srv"}, nil), "i")
		if m.form == nil {
			t.Fatalf("i left mode %v on %q, want the form", m.mode, tc.page.Rows)
		}
		if got := seedString(m.form.values()["namespace"]); got != tc.want {
			t.Errorf("the form of %q has %q for its namespace, want %q", tc.page.Rows, got, tc.want)
		}
	}
	// The row that has no name is not the one its page was narrowed to.
	m := listingOf(t, shopRegistry(t, shopRows([]view.Column{{Name: "Item"}}, "—")), "shop.list", map[string]any{"name": "we"}, nil)
	if asked := press(t, m, "i"); asked.form == nil || seedString(asked.form.values()["name"]) != "" {
		t.Errorf("i on a row with no name left mode %v with %v, want the form that asks for it", asked.mode, asked.lastValues)
	}
	// Nor is a record's own page about what it was looked for by.
	m = listingOf(t, shopRegistry(t, view.KeyValue{Pairs: []view.Pair{{Key: "Name", Value: "web"}}}), "shop.list", map[string]any{"name": "we"}, nil)
	if ran := press(t, m, "o"); ran.mode != modeRunning || ran.lastValues["name"] != "web" {
		t.Errorf("o on the page of web ran with %v (mode %v)", ran.lastValues, ran.mode)
	}
	// A cell cannot fill a list, so its column answers for none.
	labelled := shopRows([]view.Column{{Name: "Name"}, {Name: "Labels"}}, "web", "a, b, c")
	m = listingOf(t, shopRegistry(t, labelled), "shop.list", map[string]any{"labels": []string{"a"}}, nil)
	if got, _ := ranWith(t, m, "enter"); seedString(got["labels"]) != "a" {
		t.Errorf("enter ran with the labels %v, want the page's", got["labels"])
	}
}

// What changes something is given the place to look and never a switch: a switch is what
// makes a call reach further than the one record, and nobody read this one before it ran.
func TestAWriteThatRunsAtOnceIsGivenNoSwitchOfThePage(t *testing.T) {
	m := listingOf(t, shopRegistry(t, justNames), "shop.list", map[string]any{"namespace": "prod", "recursive": true}, nil)
	got, formed := ranWith(t, m, "p")
	if formed || got["namespace"] != "prod" {
		t.Errorf("a write ran with %v (a form: %v), want the namespace of its page", got, formed)
	}
	if _, went := got["recursive"]; went {
		t.Errorf("a write was given the switch its page was read with: %v", got)
	}
}

// A Local input is for a person to give, so the key does not hand it on; and the record
// was read with it, so the call without it is another call. It is asked instead, with the
// value in its box.
func TestALocalInputOfThePageIsAskedOnTheFormOfItsKey(t *testing.T) {
	for _, key := range []string{"enter", "i"} {
		m := listingOf(t, shopRegistry(t, justNames), "shop.list", map[string]any{"home": "/srv/keys", "namespace": "prod"}, nil)
		if key == "enter" {
			m = pressAll(t, m, keyEnter)
		} else {
			m = press(t, m, key)
		}
		if m.mode != modeForm {
			t.Fatalf("%s left mode %v with %v, want the form", key, m.mode, m.lastValues)
		}
		if got := m.form.values(); got["home"] != "/srv/keys" || got["namespace"] != "prod" || got["name"] != "web" {
			t.Errorf("%s opened a form of %v, want the folder, the namespace and the row", key, got)
		}
	}
	m := listingOf(t, shopRegistry(t, justNames), "shop.list", map[string]any{"home": ""}, nil)
	if _, formed := ranWith(t, m, "enter"); formed {
		t.Error("a Local input given empty stopped the key on a form")
	}
}

// What the configuration states is read by the call itself, and is not handed to it as
// something a person gave: a call that states its own is given its own.
func TestWhatTheConfigurationStatesIsNotHandedOn(t *testing.T) {
	m := listingOf(t, shopRegistry(t, justNames), "shop.list", nil, map[string]any{"namespace": "stated"})
	if got, _ := ranWith(t, m, "enter"); len(got) != 0 {
		t.Errorf("enter ran with %v, on a page nobody gave anything", got)
	}
}

// What went along to one page goes along from it, so a record two keys deep is still
// looked for where the first page was.
func TestWhatWentAlongGoesOnFromThere(t *testing.T) {
	m := listingOf(t, shopRegistry(t, justNames), "shop.list", map[string]any{"namespace": "prod"}, nil)
	opened, cmd := m.Update(keyEnter)
	if got, _ := ranWith(t, ranHere(t, opened.(Model), cmd), "s"); got["namespace"] != "prod" {
		t.Errorf("the second key ran with %v, want the namespace of the first page", got)
	}
}

// A key that reads nothing off the screen needs nobody's identity, so it is not handed the
// record its page is about, which is what the page takes by its place. The rest of what
// the page was read with is not about that record, and goes along.
func TestAKeyWithNoSourceIsNotGivenTheRecordOfItsPage(t *testing.T) {
	m := foldersOn(t, map[string]any{"path": "srv", "scope": "mine"})
	if home := press(t, m, "H"); home.mode != modeRunning || !maps.Equal(home.lastValues, map[string]any{"scope": "mine"}) {
		t.Errorf("H on srv ran with %v (mode %v), want the scope and not the folder", home.lastValues, home.mode)
	}
}
