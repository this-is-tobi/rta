package tui

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A key of a row fills every box whose column its Seed names. One of the record's own page
// filled the boxes the target insists on and dropped the others without a word: the form
// of `move` asked where web-1 is, under a page that says it.
func TestAKeyOfARecordsPageFillsEveryBoxItsSeedNames(t *testing.T) {
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	name := plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "which one"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "rack", Summary: "racks", Capabilities: []plugin.Capability{
		{ID: "rack.show", Summary: "show", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{name}, Actions: []plugin.Action{
			{Key: "m", Label: "move", Target: "rack.move", Source: plugin.ActionSelf,
				Seed: map[string]string{"from": "Zone", "slots": "Height", "note": "Remark", "floor": "Level"}}}},
		{ID: "rack.move", Summary: "move", Safety: plugin.Write, Run: run, Inputs: []plugin.Field{name,
			{Name: "from", Type: plugin.String, Help: "the zone it leaves"},
			{Name: "slots", Type: plugin.Int, Help: "how many it takes"},
			{Name: "note", Type: plugin.String, Help: "why"},
			{Name: "floor", Type: plugin.Int, Help: "which floor"},
			{Name: "to", Type: plugin.String, Help: "the zone it goes to"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.current, m.lastValues = mustCap(t, reg, "rack.show"), map[string]any{"name": "web-1"}
	m.result.raw = view.KeyValue{Pairs: []view.Pair{
		{Key: "zone", Value: "eu-1"}, {Key: "height", Value: "2"}, {Key: "remark", Value: "—"}, {Key: "level", Value: "ground"}, {Key: "to", Value: "nowhere"}, {Value: "a line of no name"},
	}}
	act := capActions(reg, "rack.show")[0]
	base, _, ok := m.actionSeed(act, rowCursor{})
	// Neither the dash of a line that holds nothing, nor a word where a number goes, nor a
	// line nobody mapped: those boxes are the person's.
	if want := map[string]any{"name": "web-1", "from": "eu-1", "slots": 2}; !ok || !maps.Equal(base, want) {
		t.Errorf("m on the page of web-1 fills %v, want %v", base, want)
	}
}

// unitPage is a TUI on the page of web-1, pairs and the lines of it the page masks: R
// restarts web-1 asking first, with note, zone and badge read off the lines of the page
// its Seed names. badge is required. ran is the calls that were made.
func unitPage(t *testing.T, ran *[]string, pairs []view.Pair, masked ...string) Model {
	t.Helper()
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.show", Summary: "unit", Safety: plugin.Read, Inputs: []plugin.Field{unit},
			Actions: []plugin.Action{{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionSelf, Confirm: true,
				Seed: map[string]string{"note": "Join key", "zone": "Zone", "badge": "Badge"}}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.KeyValue{Pairs: pairs, Redacted: masked}, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{unit, {Name: "note", Type: plugin.String, Help: "n"}, {Name: "zone", Type: plugin.String, Help: "z"},
				{Name: "badge", Type: plugin.String, Help: "b", Required: true}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*ran = append(*ran, "note="+req.String("note")+" zone="+req.String("zone")+" badge="+req.String("badge"))
				return view.Text{Body: "done"}, nil
			}},
	}}
	m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, p), tea.WindowSizeMsg{Width: 120, Height: 16})
	m.current, m.lastValues = mustCap(t, m.reg, "site.unit.show"), map[string]any{"unit": "web-1"}
	return delivered(t, m, m.startRun(m.current, m.lastValues, false))
}

// A line the page masks is not read into a box: the page showed `Join key ••••••`, and the
// line of the key that read it said the key in the clear. A box it would fill is the
// person's; one the target insists on stops the key, saying why.
func TestAMaskedLineOfAPageIsNeverReadIntoABox(t *testing.T) {
	word := "hunt" + "er2"
	var ran []string
	m := pressing(t, unitPage(t, &ran, []view.Pair{{Key: "Join key", Value: word}, {Key: "Zone", Value: "eu-1"}, {Key: "Badge", Value: "b7"}},
		"Join key"), "R")
	if m.armed == nil || strings.Contains(plain(m.View().Content), word) || !strings.Contains(footLine(m), "zone eu-1, badge b7") {
		t.Fatalf("the screen says:\n%s", plain(m.View().Content))
	}
	if pressing(t, m, "enter"); !slices.Equal(ran, []string{"note= zone=eu-1 badge=b7"}) {
		t.Errorf("enter ran %q", ran)
	}
	m = pressing(t, unitPage(t, &ran, []view.Pair{{Key: "Zone", Value: "eu-1"}, {Key: "Badge", Value: word}}, "Badge"), "R")
	if m.armed != nil || len(ran) != 1 || m.flashBad != "this page masks its Badge, and restart reads nothing masked" {
		t.Errorf("R on a page that masks the line of a box it needs: asked %v, ran %q, said %q", m.armed != nil, ran, m.flashBad)
	}
}

// Nor is a cell a list masks.
func TestAMaskedCellOfARowIsNeverReadIntoABox(t *testing.T) {
	word := "hunt" + "er2"
	var ran []string
	m := rowBoard(t, &ran, 120, 24, map[string]string{"unit": "web-1", "owner": word, "zone": "eu-1"}, nil)
	table := m.result.view.(view.Table)
	table.Redacted = []string{"owner"}
	m.result.view, m.result.raw = table, table
	m = pressing(t, m, "R")
	if m.armed == nil || strings.Contains(footLine(m), word) || !strings.Contains(footLine(m), "zone eu-1") {
		t.Fatalf("the line says %q", footLine(m))
	}
	if pressing(t, m, "enter"); len(ran) != 1 || strings.Contains(ran[0], word) {
		t.Errorf("enter ran %q", ran)
	}
	// One the key acts on stops it.
	m = rowBoard(t, &ran, 120, 24, map[string]string{"unit": "web-1"}, nil)
	table = m.result.view.(view.Table)
	table.Redacted = []string{"Unit"}
	m.result.view, m.result.raw = table, table
	if m = pressing(t, m, "R"); m.armed != nil || m.flashBad != "this row's Unit is masked, and restart reads nothing masked" {
		t.Errorf("R on a row whose name is masked: asked %v, said %q", m.armed != nil, m.flashBad)
	}
}

// A name drawn quoted on a page is a drawing of a name the page sent no other way, and is
// not the name: read into a box, the key acted on `"sh\u200bop"`, a namespace nobody has.
// The box is left to the person, as a row's is, and a key with no box to leave it to stops,
// whether the target insists on the line or not: left out, the call went without it.
func TestANameAPageDrawsQuotedIsNotReadAsItsDrawing(t *testing.T) {
	quoted := plugin.ListedName("sh" + string(rune(0x200b)) + "op")
	var ran []string
	page := unitPage(t, &ran, []view.Pair{{Key: "Zone", Value: quoted}, {Key: "Badge", Value: "b7"}, {Key: "Join key", Value: "a b"}})
	act := capActions(page.reg, "site.unit.show")[0]
	act.bare, act.confirm = false, false
	if base, _, ok := page.actionSeed(act, rowCursor{}); !ok || base["zone"] != nil || base["note"] != "a b" || base["badge"] != "b7" {
		t.Errorf("a key with a form on the page reads %v (ok %v), want the zone box left empty", base, ok)
	}
	for line, pairs := range map[string][]view.Pair{
		"Zone":  {{Key: "Zone", Value: quoted}, {Key: "Badge", Value: "b7"}},
		"Badge": {{Key: "Badge", Value: quoted}},
	} {
		m := pressing(t, unitPage(t, &ran, pairs), "R")
		if m.armed != nil || len(ran) != 0 || m.flashBad != "this page shows its "+line+" escaped, and sent no name to restart with it" {
			t.Errorf("R on a page that draws its %s quoted: asked %v, ran %q, said %q", line, m.armed != nil, ran, m.flashBad)
		}
	}
}
