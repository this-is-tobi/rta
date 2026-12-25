package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A bare key onto a destructive target opens the page that asks at once, and nothing else
// about the gate moves: whatever the key was pressed on, nothing is destroyed but by enter
// on that page, and the page says what the call goes out with or the form comes before it.

// farm is a list of units and what x on a row of it removes, on enter once the page was
// read. It holds every call of farm.unit.rm there was, a dry run told from the real one.
type farm struct {
	dry, real []string
	// columns is the list beside the unit's name, and row what the first unit has there.
	columns, row []string
	// extra is what farm.unit.rm takes beside the unit, and listed what the list takes.
	extra, listed []plugin.Field
	// outside says the plugin is not one of rta's own, whose dry run is not trusted.
	outside bool
}

func (f *farm) plugin() plugin.Plugin {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Positional: true, Required: true, Help: "which one"}
	table := view.Table{Columns: []view.Column{{Name: "Unit"}},
		Rows: [][]string{append([]string{"web-1"}, f.row...), append([]string{""}, f.row...)}, Total: 2}
	for _, name := range f.columns {
		table.Columns = append(table.Columns, view.Column{Name: name})
	}
	remove := plugin.Action{Key: "x", Label: "remove", Target: "farm.unit.rm", Source: plugin.ActionRow, Bare: true}
	own := remove
	own.Source = plugin.ActionSelf
	return plugin.Plugin{Name: "farm", Summary: "a farm", Capabilities: []plugin.Capability{
		{ID: "farm.unit.list", Summary: "units", Safety: plugin.Read, Inputs: f.listed, Actions: []plugin.Action{remove},
			Run: func(context.Context, plugin.Request) (view.View, error) { return table, nil }},
		{ID: "farm.unit.show", Summary: "a unit", Safety: plugin.Read, Inputs: append([]plugin.Field{unit}, f.listed...),
			Actions: []plugin.Action{own},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				return view.KeyValue{Pairs: []view.Pair{{Key: "unit", Value: req.String("unit")}}}, nil
			}},
		{ID: "farm.unit.rm", Summary: "remove", Safety: plugin.Destructive, Flash: true,
			Inputs: append([]plugin.Field{unit, {Name: "purge", Type: plugin.Bool, Help: "for good"}}, f.extra...),
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				said := req.String("unit")
				for _, in := range append([]plugin.Field{{Name: "purge"}}, f.extra...) {
					if v, given := req.Values()[in.Name]; given && says(v) {
						said += fmt.Sprintf(" %s=%v", in.Name, v)
					}
				}
				if req.DryRun {
					f.dry = append(f.dry, said)
					return view.Text{Body: "would remove " + req.String("unit")}, nil
				}
				f.real = append(f.real, said)
				return view.Text{Body: "removed " + req.String("unit")}, nil
			}},
	}}
}

// board is the TUI on the answer of id given values, with two environments that state a
// host for the farm and on switched on.
func (f *farm) board(t *testing.T, id, on string, values map[string]any) Model {
	t.Helper()
	noHistory(t)
	origin, named := registry.Origin{Path: "/opt/bin/rta-plugin-farm", Digest: strings.Repeat("a", 64)}, "farm"
	if f.outside {
		named += "@" + origin.Short()
	}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{named: conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{named: conn(map[string]any{"host": "staging.internal"})}},
	}}, config.Dashboard{}, f.plugin())
	if f.outside {
		m.reg = registry.New()
		if err := m.reg.RegisterFrom(f.plugin(), origin); err != nil {
			t.Fatal(err)
		}
	}
	switchTo(t, on)
	m = tickedOver(t, sent(t, m, tea.WindowSizeMsg{Width: 100, Height: 30}))
	c := mustCap(t, m.reg, id)
	m.current, m.lastValues = c, values
	m = delivered(t, m, m.startRun(c, values, false))
	if m.mode != modeResult || m.result.err != nil {
		t.Fatalf("mode %v with %v, want the page", m.mode, m.result.err)
	}
	return m
}

// onlyFromItsPage submits every form and answers every question m is on until the unit is
// removed, and holds that the last screen before it was the page that asks. It returns the
// text of that page.
func (f *farm) onlyFromItsPage(t *testing.T, m Model) string {
	t.Helper()
	for range 4 {
		if len(f.real) != 0 {
			t.Fatalf("%q ran and nobody was asked", f.real)
		}
		page, asked := plain(m.confirmView()), m.mode == modeConfirm
		if asked {
			m = pressing(t, m, "enter")
		} else {
			m = pump(t, m, pressFor("ctrl+s"))
		}
		if len(f.real) != 0 {
			if !asked {
				t.Fatalf("%q ran off a screen in mode %v and not off its page", f.real, m.mode)
			}
			return page
		}
	}
	t.Fatalf("nothing was removed: mode %v, %v", m.mode, m.result.err)
	return ""
}

// boxFor is whether the form m is on asks about input.
func boxFor(m Model, input string) bool {
	return slices.ContainsFunc(m.form.fields, func(f plugin.Field) bool { return f.Name == input })
}

func TestABareKeyOntoADestructiveTargetOpensThePageThatAsks(t *testing.T) {
	for name, id := range map[string]string{"off a row": "farm.unit.list", "off the record's own page": "farm.unit.show"} {
		t.Run(name, func(t *testing.T) {
			var f farm
			values := map[string]any{}
			if id == "farm.unit.show" {
				values["unit"] = "web-1"
			}
			m := pressing(t, f.board(t, id, "", values), "x")
			if m.mode != modeConfirm || !slices.Equal(f.dry, []string{"web-1"}) || len(f.real) != 0 {
				t.Fatalf("x left mode %v, with %q previewed and %q run; want the page and nothing run", m.mode, f.dry, f.real)
			}
			if page := plain(m.confirmView()); !strings.Contains(page, "would remove web-1") || !strings.Contains(page, "nothing has run yet") {
				t.Errorf("the page does not say what enter would do:\n%s", page)
			}
			back := pressing(t, m, "esc")
			if back.mode != modeResult || back.current.ID != id || len(f.real) != 0 {
				t.Errorf("esc went to mode %v on %s and ran %q", back.mode, back.current.ID, f.real)
			}
			f.onlyFromItsPage(t, m)
			if !slices.Equal(f.real, []string{"web-1"}) {
				t.Errorf("enter ran %q", f.real)
			}
		})
	}
}

// The box the key left out is one press away, and what is said there is asked about again.
func TestTheBoxesOfABareRemovalAreBehindE(t *testing.T) {
	var f farm
	m := pressing(t, pressing(t, f.board(t, "farm.unit.list", "", nil), "x"), "e")
	if m.mode != modeForm || m.form == nil || len(f.real) != 0 {
		t.Fatalf("e left mode %v and ran %q", m.mode, f.real)
	}
	if !boxFor(m, "purge") || m.form.values()["unit"] != "web-1" {
		t.Fatalf("the form is about %v, with boxes for %v", m.form.values()["unit"], m.form.fields)
	}
	f.dry = nil
	m = pump(t, m, pressFor("ctrl+s"))
	if m.mode != modeConfirm || len(f.real) != 0 || !slices.Equal(f.dry, []string{"web-1"}) {
		t.Fatalf("the form went on to mode %v, previewed %q and ran %q; want its page again", m.mode, f.dry, f.real)
	}
	if out := pressing(t, pressing(t, m, "e"), "esc"); len(f.real) != 0 || out.mode == modeRunning {
		t.Errorf("esc on the form left mode %v and ran %q", out.mode, f.real)
	}
	f.onlyFromItsPage(t, m)
}

// What the page of a removal does not say is in a box before it: a dry run names the
// record, and nothing holds it to the namespace or the server that came with the key.
func TestABareRemovalNeverLeavesOutWhatThePageDoesNotSay(t *testing.T) {
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	file := plugin.Field{Name: "file", Type: plugin.Path, Local: true, Help: "which file"}
	shop := map[string]any{"namespace": "shop"}
	for name, tc := range map[string]struct {
		farm  farm
		given map[string]any
		box   string // the box the form has for it, or none where the row gave it
		says  string // what the form's title or its box shows, or the page where there is no form
	}{
		"an input that came along": {farm{extra: []plugin.Field{namespace}, listed: []plugin.Field{namespace}}, shop, "namespace", "shop"},
		"one the row has a column for": {farm{extra: []plugin.Field{namespace}, columns: []string{"Namespace"}, row: []string{"shop"}},
			nil, "purge", "remove: web-1 (namespace shop)"},
		"a list of them": {farm{extra: []plugin.Field{{Name: "tag", Type: plugin.StringSlice, Help: "which"}},
			listed: []plugin.Field{{Name: "tag", Type: plugin.StringSlice, Help: "which"}}},
			map[string]any{"tag": []string{"old"}}, "tag", "old"},
		"the server the list was read from": {farm{extra: []plugin.Field{host}, listed: []plugin.Field{host}},
			map[string]any{"host": "other.internal"}, "host", "other.internal"},
		"what only a person gives": {farm{extra: []plugin.Field{file}, listed: []plugin.Field{file}},
			map[string]any{"file": "/srv/units"}, "file", "/srv/units"},
		"what only a person gives, to a plugin's own": {farm{outside: true, extra: []plugin.Field{file}, listed: []plugin.Field{file}},
			map[string]any{"file": "/srv/units"}, "file", "/srv/units"},
	} {
		t.Run(name, func(t *testing.T) {
			f := tc.farm
			m := pressing(t, f.board(t, "farm.unit.list", "", tc.given), "x")
			if m.mode != modeForm || m.form == nil || len(f.dry) != 0 || len(f.real) != 0 {
				t.Fatalf("x left mode %v, previewed %q and ran %q; want the form", m.mode, f.dry, f.real)
			}
			if !boxFor(m, tc.box) {
				t.Errorf("the form has no box for %s", tc.box)
			}
			if shown := plain(m.formView()); !strings.Contains(shown, tc.says) {
				t.Errorf("the form does not say %q:\n%s", tc.says, shown)
			}
			f.onlyFromItsPage(t, m)
		})
	}
}

// The page of a plugin outside this binary is the inputs of the call, every one of them,
// so that what came along is read there and needs no form first.
func TestAPluginsRemovalSaysWhatCameAlongOnItsPage(t *testing.T) {
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	f := farm{outside: true, extra: []plugin.Field{namespace}, listed: []plugin.Field{namespace}}
	m := pressing(t, f.board(t, "farm.unit.list", "", map[string]any{"namespace": "shop"}), "x")
	if m.mode != modeConfirm || len(f.dry) != 0 || len(f.real) != 0 {
		t.Fatalf("x left mode %v, asked the plugin %q and ran %q; want its page and nothing asked of it", m.mode, f.dry, f.real)
	}
	page := f.onlyFromItsPage(t, m)
	for _, want := range []string{"will run with", "web-1", "namespace", "shop"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	if !slices.Equal(f.real, []string{"web-1 namespace=shop"}) {
		t.Errorf("enter ran %q, want the call on the page", f.real)
	}
}

// The page says which environment it is about, and enter after another was switched on is
// answered with that one's page.
func TestABareRemovalSaysWhichEnvironmentItIsIn(t *testing.T) {
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	for name, tc := range map[string]struct {
		outside bool
		values  map[string]any
		from    string
	}{
		"the one switched on":              {false, nil, "staging"},
		"one picked for the list":          {false, picks("prod"), "prod"},
		"a plugin's, the one switched on":  {true, nil, "staging"},
		"a plugin's, picked past that one": {true, picks("prod"), "prod"},
	} {
		t.Run(name, func(t *testing.T) {
			f := farm{outside: tc.outside, extra: []plugin.Field{host}, listed: []plugin.Field{host}}
			m := pressing(t, f.board(t, "farm.unit.list", "staging", tc.values), "x")
			if m.mode != modeConfirm || len(f.real) != 0 {
				t.Fatalf("x left mode %v and ran %q; want its page", m.mode, f.real)
			}
			if line := lineOver(m); !strings.Contains(line, "from "+tc.from) {
				t.Errorf("the line over the page says %q, want %s on it", line, tc.from)
			}
			if tc.values == nil {
				switchTo(t, "prod")
				m = pressing(t, m, "enter")
				if m.mode != modeConfirm || len(f.real) != 0 || !strings.Contains(lineOver(m), "from prod") {
					t.Fatalf("enter after the switch left mode %v over %q and ran %q", m.mode, lineOver(m), f.real)
				}
			}
			f.onlyFromItsPage(t, m)
			if want := []string{"web-1 host=prod.internal"}; !slices.Equal(f.real, want) {
				t.Errorf("it ran %q, want %q", f.real, want)
			}
		})
	}
}

// A call to another machine is signed with a passphrase nobody typed for a removal, so its
// box comes first, with the machine the list was read from.
func TestABareRemovalOnAnotherMachineAsksForWhatSignsIt(t *testing.T) {
	server := plugin.Field{Name: "server", Type: plugin.String, Local: true, Remote: true, Help: "which machine"}
	pass := plugin.Field{Name: "passphrase", Type: plugin.Secret, With: "server", Help: "what signs a request to server"}
	fields := []plugin.Field{server, pass}
	f := farm{extra: fields, listed: fields}
	m := pressing(t, f.board(t, "farm.unit.list", "", map[string]any{"server": "prod", "passphrase": "typed-to-read"}), "x")
	if m.mode != modeForm || m.form == nil || len(f.dry) != 0 || len(f.real) != 0 {
		t.Fatalf("x left mode %v, previewed %q and ran %q; want the form", m.mode, f.dry, f.real)
	}
	if box, asks := m.form.bindings["passphrase"]; !asks || *box != "" || m.form.values()["server"] != "prod" {
		t.Errorf("the form goes to %v, its passphrase asked for: %v", m.form.values()["server"], asks)
	}
	f.onlyFromItsPage(t, m)

	f = farm{extra: fields, listed: fields}
	if m = pressing(t, f.board(t, "farm.unit.list", "", nil), "x"); m.mode != modeConfirm {
		t.Errorf("on this machine x left mode %v, want the page: nothing is signed", m.mode)
	}
}

// A secret nobody gave has a box before the page, and not a page that says the call was
// refused for it.
func TestABareRemovalAsksForASecretNothingSupplies(t *testing.T) {
	token := plugin.Field{Name: "token", Type: plugin.Secret, Help: "who asks"}
	for name, outside := range map[string]bool{"rta's own": false, "a plugin's": true} {
		f := farm{outside: outside, extra: []plugin.Field{token}}
		m := pressing(t, f.board(t, "farm.unit.list", "", nil), "x")
		if m.mode != modeForm || m.form == nil || len(f.dry) != 0 || len(f.real) != 0 {
			t.Fatalf("%s: x left mode %v, previewed %q and ran %q; want the form", name, m.mode, f.dry, f.real)
		}
		if !boxFor(m, "token") {
			t.Errorf("%s: the form has no box for the token", name)
		}
	}
}

// A row that names nothing has nothing to remove: the key stops there, and no page asks
// about a call with a hole in it.
func TestABareRemovalStopsAtARowThatNamesNothing(t *testing.T) {
	var f farm
	m := pressing(t, pressing(t, f.board(t, "farm.unit.list", "", nil), "down"), "x")
	if m.mode != modeResult || len(f.dry) != 0 || len(f.real) != 0 || !strings.Contains(m.flashBad, "no Unit to remove") {
		t.Errorf("mode %v, previewed %q, ran %q, said %q", m.mode, f.dry, f.real, m.flashBad)
	}
}

// pressedX is x on the entry of a store, off the list or off the entry's own page, by the
// keys kv declares.
func pressedX(t *testing.T, m Model, tbl view.Table, id string) Model {
	t.Helper()
	at := slices.IndexFunc(capActions(m.reg, id), func(a capAction) bool { return a.key == "x" })
	if at < 0 {
		t.Fatalf("%s has no x", id)
	}
	m.current = mustCap(t, m.reg, id)
	if id == "kv.show" {
		m.lastValues = map[string]any{"key": "db-password"}
	}
	next, cmd := m.runAction(capActions(m.reg, id)[at], rowCursor{table: tbl, row: 1})
	return delivered(t, next.(Model), cmd)
}

// x on an entry is x and then enter once the store is open in this TUI, and a locked one
// asks for its passphrase as it always did: no page about a store nobody could read.
func TestRemovingAnEntryIsTwoKeysInAnOpenStoreAndAsksInALockedOne(t *testing.T) {
	for _, id := range []string{"kv.list", "kv.show"} {
		t.Run(id, func(t *testing.T) {
			m, tbl := kvModel(t)
			warmStore(t, m)
			page := pressedX(t, m, tbl, id)
			if page.mode != modeConfirm || page.result.err != nil {
				t.Fatalf("with the store open x left mode %v with %v, want the page", page.mode, page.result.err)
			}
			said := plain(page.confirmView())
			if !strings.Contains(said, "would remove db-password") || strings.Contains(said, "correct horse") {
				t.Errorf("the page is\n%s", said)
			}
			boxes := pressing(t, page, "e")
			if boxes.mode != modeForm || boxes.form.values()["key"] != "db-password" {
				t.Fatalf("e left mode %v, about %v", boxes.mode, boxes.form)
			}
			if !boxFor(boxes, "purge") {
				t.Error("the boxes behind e have none for purge")
			}

			kv.ForgetSession()
			locked := pressedX(t, m, tbl, id)
			if locked.mode != modeForm || locked.form == nil {
				t.Fatalf("with the store locked x left mode %v, want the form", locked.mode)
			}
			for _, name := range []string{"passphrase", "identity", "purge"} {
				if !boxFor(locked, name) {
					t.Errorf("the form of a locked store has no box for %s", name)
				}
			}
		})
	}
}

// x on a note is x and then enter, off the list and off its own page. What it keeps, and
// that it can keep nothing, is on the page and behind e.
func TestRemovingANoteIsTwoKeysAndPurgeIsBehindE(t *testing.T) {
	for _, id := range []string{"note.list", "note.show"} {
		t.Run(id, func(t *testing.T) {
			noHistory(t)
			t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			reg := realRegistry(t)
			asked := func(id string, values map[string]any) (view.View, error) {
				return mustCap(t, reg, id).Run(context.Background(), plugin.NewRequest(values, false, false))
			}
			if _, err := asked("note.add", map[string]any{"title": "water the plants"}); err != nil {
				t.Fatal(err)
			}
			there := func() bool { _, err := asked("note.show", map[string]any{"id": 1}); return err == nil }

			m := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 100, Height: 30})
			values := map[string]any{}
			if id == "note.show" {
				values["id"] = 1
			}
			m.current, m.lastValues = mustCap(t, reg, id), values
			m = delivered(t, m, m.startRun(m.current, values, false))

			m = pressing(t, m, "x")
			if m.mode != modeConfirm || !there() || !strings.Contains(plain(m.confirmView()), "would remove note 1: water the plants") {
				t.Fatalf("x left mode %v, the note still there: %v; want the page:\n%s", m.mode, there(), plain(m.confirmView()))
			}
			boxes := pressing(t, m, "e")
			if boxes.mode != modeForm || !boxFor(boxes, "purge") || !there() {
				t.Fatalf("e left mode %v, the note still there: %v; want the boxes, purge among them", boxes.mode, there())
			}
			if pressing(t, boxes, "esc"); !there() {
				t.Error("esc on the boxes removed the note")
			}
			if pressing(t, m, "esc"); !there() {
				t.Error("esc on the page removed the note")
			}
			// Back on the list, and off the page of a note that is gone.
			after := map[string]mode{"note.list": modeResult, "note.show": modeDashboard}[id]
			if m = pressing(t, m, "enter"); there() || m.mode != after {
				t.Errorf("enter left mode %v, the note still there: %v", m.mode, there())
			}
		})
	}
}
