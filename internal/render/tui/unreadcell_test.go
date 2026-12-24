package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unreadBoard is a screen on one capability of a site, and what its two targets ran with:
// a read on enter, a change that asks on R and one that does not on X.
func unreadBoard(t *testing.T, ran *[]string, source plugin.ActionSource, shown view.View, inputs ...plugin.Field) Model {
	t.Helper()
	seed := map[string]string{}
	for _, f := range inputs {
		if source == plugin.ActionSelf && !f.Positional {
			seed[f.Name] = f.Name
		}
	}
	key := func(k, target string) plugin.Action {
		return plugin.Action{Key: k, Label: target, Target: "site.unit." + target, Source: source, Seed: seed}
	}
	show, restart, stop := key("o", "logs"), key("R", "restart"), key("X", "stop")
	restart.Confirm, stop.Bare = true, true
	target := func(name string, safety plugin.Safety) plugin.Capability {
		return plugin.Capability{ID: "site.unit." + name, Summary: name, Safety: safety, Inputs: inputs,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*ran = append(*ran, name+" "+fmt.Sprint(req.Values()))
				return view.Text{Body: "up"}, nil
			}}
	}
	subject := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Positional: true}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.see", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{subject},
			Actions: []plugin.Action{show, restart, stop},
			Run:     func(context.Context, plugin.Request) (view.View, error) { return shown, nil }},
		target("logs", plugin.Read), target("restart", plugin.Write), target("stop", plugin.Write),
	}}
	m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, p), tea.WindowSizeMsg{Width: 120, Height: 20})
	m.current, m.lastValues = mustCap(t, m.reg, "site.unit.see"), map[string]any{"unit": "web-1"}
	return delivered(t, m, m.startRun(m.current, m.lastValues, false))
}

// What a row or a page shows beside the name of a record is where the record is: the web-1
// of a namespace, the web-1 of a database. A key that cannot read it does not act without
// it, on whatever web-1 the target takes for none: a read opens its form, which says why,
// and a key with no form to leave the box to stops.
func TestAKeyDoesNotActWithoutAPlaceItCannotRead(t *testing.T) {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	zone := plugin.Field{Name: "zone", Type: plugin.String, Help: "where"}
	slot := plugin.Field{Name: "slot", Type: plugin.Int, Help: "which"}
	row := func(redacted, column string, place view.Cell) view.View {
		tb := view.Table{Columns: []view.Column{{Name: "Unit", Kind: view.KindName}, {Name: column}}}
		if redacted != "" {
			tb.Redacted = []string{redacted}
		}
		tb.Add(view.Name("web-1"), place)
		return tb
	}
	page := func(redacted string, line view.Pair) view.View {
		kv := view.KeyValue{Pairs: []view.Pair{line}}
		if redacted != "" {
			kv.Redacted = []string{redacted}
		}
		return kv
	}
	for name, tc := range map[string]struct {
		source     plugin.ActionSource
		shown      view.View
		place      plugin.Field
		form, stop string
	}{
		"a masked cell": {plugin.ActionRow, row("Zone", "Zone", view.Plain("shop")), zone,
			"Zone is masked, and nothing masked is read — look over its box", "this row's Zone is masked, and %s reads nothing masked"},
		"a word for a number": {plugin.ActionRow, row("", "Slot", view.Plain("db7")), slot,
			"Slot does not read as what its box takes — look over its box", "this row's Slot does not read as what %s takes"},
		"a masked line": {plugin.ActionSelf, page("zone", view.Pair{Key: "zone", Value: "shop"}), zone,
			"zone is masked, and nothing masked is read — look over its box", "this page masks its zone, and %s reads nothing masked"},
		"a line with a word for a number": {plugin.ActionSelf, page("", view.Pair{Key: "slot", Value: "db7"}), slot,
			"slot does not read as what its box takes — look over its box", "this page's slot does not read as what %s takes"},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			on := func() Model { return unreadBoard(t, &ran, tc.source, tc.shown, unit, tc.place) }
			m := pressing(t, on(), "o")
			if len(ran) != 0 || m.mode != modeForm || m.form.textOf(tc.place.Name) != "" || m.form.textOf("unit") != "web-1" {
				t.Fatalf("the read ran %q and left mode %v", ran, m.mode)
			}
			if !strings.Contains(plain(m.View().Content), tc.form) {
				t.Errorf("the form does not say why it opened:\n%s", plain(m.View().Content))
			}
			for key, label := range map[string]string{"R": "restart", "X": "stop"} {
				if m := pressing(t, on(), key); len(ran) != 0 || m.armed != nil || m.flashBad != fmt.Sprintf(tc.stop, label) {
					t.Errorf("%s: ran %q, asked %v, said %q", key, ran, m.armed != nil, m.flashBad)
				}
			}
		})
	}
	// A dash is the record saying it has none, and the call goes without one.
	var ran []string
	pressing(t, unreadBoard(t, &ran, plugin.ActionRow, row("", "Zone", view.Plain("—")), unit, zone), "X")
	if len(ran) != 1 || strings.Contains(ran[0], "zone") {
		t.Errorf("a unit in no zone was stopped with %q", ran)
	}
}

// A target that does not insist on its record, and a list whose first column is not named
// for it: the row is still that record, and a key does not run on none of them because its
// name cannot be read.
func TestARowWhoseOwnNameCannotBeReadIsNotTakenForNone(t *testing.T) {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Positional: true}
	for _, shown := range []string{view.Name("we\xffb-1").Text, "web\ufffd"} {
		var ran []string
		tb := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}}, Rows: [][]string{{shown}}}
		m := pressing(t, unreadBoard(t, &ran, plugin.ActionRow, tb, unit), "o")
		if len(ran) != 0 || m.mode != modeForm || !strings.Contains(plain(m.View().Content), "Name is shown escaped") {
			t.Errorf("%q: ran %q, mode %v:\n%s", shown, ran, m.mode, plain(m.View().Content))
		}
	}
}
