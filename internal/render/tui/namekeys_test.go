package tui

import (
	"context"
	"maps"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keyTable is a list of names as a store's list draws them: a key holding a
// line break, drawn quoted, a plain one, and its owner, a name too.
func keyTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Key", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}, {Name: "Owner", Kind: view.KindName},
	}}
	t.Add(view.Name("a\nb"), view.Bytes(3), view.Name("ops team"))
	t.Add(view.Name("plain"), view.Bytes(40), view.Name(" padded "))
	return t
}

func keyCap(inputs ...plugin.Field) plugin.Capability {
	return plugin.Capability{ID: "demo.key.rm", Summary: "rm", Safety: plugin.Destructive, Inputs: inputs,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }}
}

// A row's key is the name the row shows, never its drawing. `"a\nb"` is how a
// key holding a line break is drawn, and seeded as drawn it reached the action
// as that spelling: a key nobody stored, or one somebody stored to be found
// that way, for x to remove. The name column's value is the name; every input
// the row shows a column for reads it, the identity and the rest alike.
func TestARowsKeyIsTheNameItShowsNotItsDrawing(t *testing.T) {
	rm := keyCap(
		plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true},
		plugin.Field{Name: "owner", Type: plugin.String},
	)
	want := []map[string]any{{"key": "a\nb", "owner": "ops team"}, {"key": "plain", "owner": " padded "}}
	for i := range want {
		base, _, ok := Model{row: i}.actionSeed(capAction{key: "x", label: "remove", cap: rm, src: srcRow, bare: true}, rowCursor{table: keyTable(), row: i})
		if !ok || !maps.Equal(base, want[i]) {
			t.Errorf("row %d seeded %q (ok %v), want %q", i, base, ok, want[i])
		}
	}

	// The first column stands in for an identity no column is named for, and
	// is read the same way.
	byID := keyCap(plugin.Field{Name: "id", Type: plugin.String, Positional: true, Required: true})
	base, _, ok := Model{}.actionSeed(capAction{key: "x", label: "remove", cap: byID, src: srcRow, bare: true}, rowCursor{table: keyTable()})
	if !ok || base["id"] != "a\nb" {
		t.Errorf("the first column seeded %q (ok %v), want the name itself", base, ok)
	}
}

// A sorted list is acted on by the row under the cursor: the values move with
// their rows, so the name seeded is the one the row shows after the sort.
func TestASortedRowSeedsItsOwnName(t *testing.T) {
	rm := keyCap(plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true})
	for _, c := range []struct {
		desc bool
		want string
	}{{true, "plain"}, {false, "a\nb"}} {
		sorted, _, ok := ordered(keyTable(), tableOrder{column: "Size", desc: c.desc})
		if !ok {
			t.Fatal("the table did not sort by Size")
		}
		base, _, ok := Model{}.actionSeed(capAction{key: "x", label: "remove", cap: rm, src: srcRow, bare: true}, rowCursor{table: sorted.(view.Table)})
		if !ok || base["key"] != c.want {
			t.Errorf("the first row sorted desc=%v seeded %q (ok %v), want %q", c.desc, base, ok, c.want)
		}
	}
}

// A name drawn quoted with no name beside it cannot be read back without
// guessing, and a guess is the bug: a bare action refuses it, saying why,
// and a form leaves its box for the person to fill.
func TestANameWithNothingToReadBackIsNeverGuessed(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}}
	tbl.Add(view.Name("a\xffb"))
	if tbl.Values != nil {
		t.Fatalf("a name that is not UTF-8 was valued %q", tbl.Values)
	}
	rm := keyCap(plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true})
	base, missing, ok := Model{}.actionSeed(capAction{key: "x", label: "remove", cap: rm, src: srcRow, bare: true}, rowCursor{table: tbl})
	if ok || missing.column != "Key" || !missing.escaped {
		t.Errorf("a bare action seeded %q (ok %v, missing %+v), want it refused for the escaped Key", base, ok, missing)
	}
	base, _, ok = Model{}.actionSeed(capAction{key: "x", label: "remove", cap: rm, src: srcRow}, rowCursor{table: tbl})
	if !ok {
		t.Fatal("an action with a form was refused")
	}
	if v, seeded := base["key"]; seeded {
		t.Errorf("an action with a form seeded the escaped key as %q, want the box left empty", v)
	}
}

// A byte that is not text is U+FFFD by the time a plugin's answer is read, and a name with
// one in it is as much a guess, in a column of either kind. A name that really holds that
// character is sent beside its drawing.
func TestANameWithACharacterLostIsNeverGuessed(t *testing.T) {
	const lost = "caf\ufffd"
	rm := capAction{key: "x", label: "remove", src: srcRow, bare: true,
		cap: keyCap(plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true})}
	valued := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}}
	valued.Add(view.Name(lost))
	for name, c := range map[string]struct {
		tbl  view.Table
		want any
	}{
		"a text column":        {view.Table{Columns: []view.Column{{Name: "Key"}}, Rows: [][]string{{lost}}}, nil},
		"a name with no value": {view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}, Rows: [][]string{{lost}}}, nil},
		"a name with its own":  {valued, lost},
		"the bytes themselves": {view.Table{Columns: []view.Column{{Name: "Key"}}, Rows: [][]string{{"caf\xe9"}}}, "caf\xe9"},
	} {
		base, missing, ok := Model{}.actionSeed(rm, rowCursor{table: c.tbl})
		if base["key"] != c.want || ok != (c.want != nil) || missing.escaped != (c.want == nil) {
			t.Errorf("%s: the key took %q (ok %v, missing %+v), want %q", name, base["key"], ok, missing, c.want)
		}
	}
	if raw, why := pageLine(view.KeyValue{Pairs: []view.Pair{{Key: "Name", Value: lost}}}, "name"); raw != "" || !why.escaped {
		t.Errorf("a line of a page gave %q (%+v), want it left", raw, why)
	}
}

// The refusal names the column and says the list sent no name to act on,
// where "this row has no Key" would deny what the row plainly shows.
func TestABareActionOnAnEscapedNameSaysWhy(t *testing.T) {
	reg := registry.New()
	err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "demo.key.list", Summary: "list", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "demo.key.show", Source: plugin.ActionRow, Bare: true}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					t := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}, Total: 1}
					t.Add(view.Name("a\xffb"))
					return t, nil
				}},
			{ID: "demo.key.show", Summary: "show", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Positional: true, Required: true, Help: "k"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "shown"}, nil
				}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	c, _ := reg.Capability("demo.key.list")
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	pressed, _ := shown.(Model).Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := pressed.(Model)
	if got.mode == modeRunning || got.current.ID != "demo.key.list" {
		t.Fatalf("enter on an escaped name left mode %v on %s, want the list kept", got.mode, got.current.ID)
	}
	if !strings.Contains(got.flashBad, "this row's Key is shown escaped") {
		t.Errorf("enter on an escaped name said %q", got.flashBad)
	}
}

// A page may take its record as a required flag rather than a positional — a
// qdrant collection's, a bucket's — and enter on a row of the list names it.
// Seed says which column holds it, so the flag is part of what the row
// identifies: read by its value, and a bare action on a row that does not
// show it stops there rather than run without it. With a form, the box is
// left for the person.
func TestASeededRequiredFlagIsPartOfTheRowsIdentity(t *testing.T) {
	show := plugin.Capability{ID: "demo.owner.show", Summary: "show", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "team", Type: plugin.String, Required: true, Config: "team"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }}
	act := capAction{key: "enter", label: "show", cap: show, src: srcRow, bare: true, seed: map[string]string{"team": "Owner"}}
	base, _, ok := Model{}.actionSeed(act, rowCursor{table: keyTable()})
	if !ok || !maps.Equal(base, map[string]any{"team": "ops team"}) {
		t.Errorf("a bare action seeded %q (ok %v), want the owner the row shows", base, ok)
	}

	keysOnly := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}}
	keysOnly.Add(view.Name("plain"))
	if base, missing, ok := (Model{}).actionSeed(act, rowCursor{table: keysOnly}); ok || missing.column != "Owner" {
		t.Errorf("a bare action on a row with no Owner seeded %q (ok %v, missing %+v), want it stopped there", base, ok, missing)
	}
	act.bare = false
	base, _, ok = Model{}.actionSeed(act, rowCursor{table: keysOnly})
	if !ok {
		t.Fatal("an action with a form was refused on a row with no Owner")
	}
	if v, seeded := base["team"]; seeded {
		t.Errorf("an action with a form seeded team as %q from a row that shows none", v)
	}
}

// Seed maps any input of the target to the column it is read from, and an
// optional one too: the row shows the owner under Owner, and the box named
// by was left empty because only a column of its own name was looked for.
func TestSeedFillsAnOptionalInputFromTheColumnItNames(t *testing.T) {
	rm := keyCap(
		plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true},
		plugin.Field{Name: "by", Type: plugin.String},
	)
	act := capAction{key: "x", label: "remove", cap: rm, src: srcRow, seed: map[string]string{"by": "Owner"}}
	base, _, ok := Model{}.actionSeed(act, rowCursor{table: keyTable()})
	if want := map[string]any{"key": "a\nb", "by": "ops team"}; !ok || !maps.Equal(base, want) {
		t.Errorf("seeded %q (ok %v), want %q", base, ok, want)
	}
}

// A record's own page names its subject in a pair, and Seed reads the flag
// from the pair it names, as it reads a positional. A bare action on a page
// that shows no such pair, and did not run with the flag, stops there.
func TestARecordsPageSeedsARequiredFlagFromThePairSeedNames(t *testing.T) {
	show := plugin.Capability{ID: "demo.owner.show", Summary: "show", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "owner", Type: plugin.String, Required: true, Config: "owner"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }}
	act := capAction{key: "o", label: "owner", cap: show, src: srcSelf, bare: true, seed: map[string]string{"owner": "owned by"}}
	page := view.KeyValue{Pairs: []view.Pair{{Key: "owned by", Value: "ops team"}}}
	base, _, ok := Model{result: resultMsg{view: page, raw: page}}.actionSeed(act, rowCursor{})
	if !ok || !maps.Equal(base, map[string]any{"owner": "ops team"}) {
		t.Errorf("the page seeded %q (ok %v), want the owner its pair names", base, ok)
	}
	other := view.KeyValue{Pairs: []view.Pair{{Key: "size", Value: "3 B"}}}
	if base, _, ok := (Model{result: resultMsg{view: other, raw: other}}).actionSeed(act, rowCursor{}); ok {
		t.Errorf("a bare action on a page with no owner seeded %q, want it stopped there", base)
	}
}

// A bare key on a record's page that does not show the line its seed reads
// did nothing and said nothing: the page could not say which owner it meant,
// and the press was dropped. It names the line it lacks, as a row names its
// cell.
func TestABareKeyOnAPageWithoutTheLineItReadsSaysSo(t *testing.T) {
	reg := registry.New()
	err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "demo.item.show", Summary: "show", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{{Key: "o", Label: "owner", Target: "demo.owner.show", Source: plugin.ActionSelf,
					Bare: true, Seed: map[string]string{"owner": "owned by"}}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.KeyValue{Pairs: []view.Pair{{Key: "size", Value: "3 B"}}}, nil
				}},
			{ID: "demo.owner.show", Summary: "owner", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{{Name: "owner", Type: plugin.String, Required: true, Help: "o"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "shown"}, nil
				}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	c, _ := reg.Capability("demo.item.show")
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v, raw: v})
	pressed, _ := shown.(Model).Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	got := pressed.(Model)
	if got.mode == modeRunning || got.current.ID != "demo.item.show" {
		t.Fatalf("o on a page with no owner left mode %v on %s, want the page kept", got.mode, got.current.ID)
	}
	if !strings.Contains(got.flashBad, "this page shows no owned by to owner") {
		t.Errorf("o on a page with no owner said %q, want it to name the line", got.flashBad)
	}
}
