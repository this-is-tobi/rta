package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A list is often shown twice: bare, as a tile refreshes it and a script reads
// it, and inside a detailed page beside other lists. One key is bound on both,
// plain for the bare list and on its section for the page, and the most
// specific binding answers: no row answers one key twice.

// twiceBound is demo.items, which binds x plain (drop) and on its section
// "items" (remove): two targets, so which of them a press runs can be told.
func twiceBound(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	target := func(id string) plugin.Capability {
		return plugin.Capability{ID: id, Summary: id, Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: id}, nil }}
	}
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.items", Summary: "items", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{
				{Key: "x", Label: "drop", Target: "demo.item.drop", Source: plugin.ActionRow, Bare: true},
				{Key: "x", Label: "remove", Target: "demo.item.remove", Source: plugin.ActionRow, Bare: true, Section: "items"},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) { return itemsOf("it", 3), nil }},
		target("demo.item.drop"),
		target("demo.item.remove"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// itemsOf is a list of n rows keyed prefix_1 onwards.
func itemsOf(prefix string, n int) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "ID", Role: view.RoleID}, {Name: "Name"}}}
	for i := 1; i <= n; i++ {
		t.Rows = append(t.Rows, []string{fmt.Sprintf("%s_%d", prefix, i), fmt.Sprintf("%s %d", prefix, i)})
	}
	t.Total = n
	return t
}

// answering are the bindings of key the cursor's place answers.
func answering(m Model, key string) []string {
	var out []string
	for _, a := range m.actionsHere() {
		if a.key == key {
			out = append(out, a.cap.ID)
		}
	}
	return out
}

func TestTheMostSpecificBindingOfAKeyAnswers(t *testing.T) {
	reg := twiceBound(t)
	for _, tc := range []struct {
		name string
		v    view.View
		want string
	}{
		{"the list that is the whole answer", itemsOf("it", 3), "demo.item.drop"},
		{"a page whose only list is in a section binding the key", view.Sections{Items: []view.Section{
			{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "items", Value: "3"}}}},
			{ID: "items", Title: "Items", View: itemsOf("it", 3)},
		}}, "demo.item.remove"},
		{"a page whose only list is in a section binding nothing", view.Sections{Items: []view.Section{
			{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "items", Value: "3"}}}},
			{ID: "others", Title: "Others", View: itemsOf("ot", 3)},
		}}, "demo.item.drop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := homeResult(t, reg, "demo.items", tc.v)
			if got := answering(m, "x"); len(got) != 1 || got[0] != tc.want {
				t.Fatalf("x is answered by %v, want %s alone", got, tc.want)
			}
			if bar := barOf(m); strings.Count(bar, "x drop")+strings.Count(bar, "x remove") != 1 {
				t.Errorf("the footer does not offer x once:\n%s", bar)
			}
			if ran := press(t, m, "x"); ran.mode != modeRunning || ran.current.ID != tc.want {
				t.Errorf("x ran %q (mode %v), want %s", ran.current.ID, ran.mode, tc.want)
			}
		})
	}
}

// On a page of several lists the section's binding answers its own rows, the
// plain one reads none of them, and on another list's row the key says where
// it acts, by the list its section names.
func TestAKeyBoundOnAListAndItsSectionAnswersOnlyThatSectionsRowsOnAPageOfSeveral(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "items", Title: "Items", View: itemsOf("it", 2)},
		{ID: "others", Title: "Others", View: itemsOf("ot", 2)},
	}}
	m := homeResult(t, twiceBound(t), "demo.items", page)
	if got := answering(m, "x"); len(got) != 1 || got[0] != "demo.item.remove" {
		t.Fatalf("x on a row of Items is answered by %v, want demo.item.remove alone", got)
	}
	m = pressAll(t, m, keyDown, keyDown)
	standsOn(t, m, "others", 0, "ot_1")
	if got := answering(m, "x"); len(got) != 0 {
		t.Fatalf("x on a row of Others is answered by %v, want nothing", got)
	}
	got := press(t, m, "x")
	if want := "x remove acts on a row of Items; the cursor is in Others"; got.mode == modeRunning || !strings.Contains(got.flashBad, want) {
		t.Errorf("x on a row of Others left mode %v and said %q, want %q", got.mode, got.flashBad, want)
	}
}
