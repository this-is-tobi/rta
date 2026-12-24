package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A read that needs nothing but the name of the row runs at once, and ran without what the
// row showed escaped beside it: enter on the web-1 of one namespace opened the web-1 of the
// default one. Its form opens instead, with the box empty and the reason under it, from a
// row and from a record's own page alike.
func TestAReadIsNotMadeWithoutTheCellTheRowShowsEscaped(t *testing.T) {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	var ran []string
	place := "shop"
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read,
			Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "site.unit.show", Source: plugin.ActionRow}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				tb := view.Table{Columns: []view.Column{{Name: "Unit", Kind: view.KindName}, {Name: "Namespace", Kind: view.KindName}}}
				tb.Add(view.Name("web-1"), view.Name(place))
				return tb, nil
			}},
		{ID: "site.unit.show", Summary: "show", Safety: plugin.Read, Inputs: []plugin.Field{unit, namespace},
			Actions: []plugin.Action{{Key: "o", Label: "logs", Target: "site.unit.logs", Source: plugin.ActionSelf,
				Seed: map[string]string{"namespace": "Zone"}}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				ran = append(ran, "show "+req.String("namespace")+"/"+req.String("unit"))
				return view.KeyValue{Pairs: []view.Pair{{Key: "Zone", Value: view.Name(place).Text}}}, nil
			}},
		{ID: "site.unit.logs", Summary: "logs", Safety: plugin.Read, Inputs: []plugin.Field{unit, namespace},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				ran = append(ran, "logs "+req.String("namespace")+"/"+req.String("unit"))
				return view.Text{Body: "up"}, nil
			}},
	}}
	opened := func(id string, given map[string]any) Model {
		m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, p), tea.WindowSizeMsg{Width: 100, Height: 20})
		m.current, m.lastValues = mustCap(t, m.reg, id), given
		m = delivered(t, m, m.startRun(m.current, given, false))
		return m
	}
	leftToAForm := func(m Model, column, namespace string) {
		t.Helper()
		if len(ran) != 0 || m.mode != modeForm {
			t.Fatalf("the key ran %q and left mode %v, want the form", ran, m.mode)
		}
		if got := m.form.values(); got["unit"] != "web-1" || m.form.textOf("namespace") != namespace {
			t.Errorf("the form opened with %v, want web-1 and namespace %q", got, namespace)
		}
		if !strings.Contains(plain(m.View().Content), column+" is shown escaped") {
			t.Errorf("the form does not say why it opened:\n%s", plain(m.View().Content))
		}
	}

	page := pressing(t, opened("site.unit.list", nil), "enter")
	if pressing(t, page, "o"); !slices.Equal(ran, []string{"show shop/web-1", "logs shop/web-1"}) {
		t.Fatalf("a namespace that reads as itself ran %q", ran)
	}
	place = "sh\xffop"
	list := opened("site.unit.list", nil)
	page = opened("site.unit.show", map[string]any{"unit": "web-1"})
	asked := opened("site.unit.show", map[string]any{"unit": "web-1", "namespace": "shop"})
	ran = nil
	leftToAForm(pressing(t, list, "enter"), "Namespace", "")
	leftToAForm(pressing(t, page, "o"), "Zone", "")
	// What somebody gave the page is known, and is in the box to be looked over.
	leftToAForm(pressing(t, asked, "o"), "Zone", "shop")
}
