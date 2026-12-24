package tui

import (
	"context"
	"maps"
	"testing"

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
