package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// shopPlugin has a capability for each way a run starts: a list with rows,
// toggles and more of them to ask for, a form that is a write, one asked in
// two stages, a destructive one, one that runs on enter and one that fails.
func shopPlugin() plugin.Plugin {
	id := plugin.Field{Name: "id", Type: plugin.Int, Positional: true, Required: true, Help: "which order"}
	said := func(text string) func(context.Context, plugin.Request) (view.View, error) {
		return func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: text}, nil }
	}
	return plugin.Plugin{
		Name: "shop", Summary: "orders",
		Capabilities: []plugin.Capability{
			{ID: "shop.list", Summary: "the orders of a team", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{
					{Name: "team", Type: plugin.String, Required: true, Help: "whose"},
					{Name: "limit", Type: plugin.Int, Default: 2, Min: 1, Max: 50, Help: "how many"},
					{Name: "all", Type: plugin.Bool, Help: "closed ones too"},
					{Name: "token", Type: plugin.Secret, Help: "for a private shop"},
				},
				Toggles: []plugin.Toggle{{Key: "V", Label: "closed", Input: "all"}},
				Actions: []plugin.Action{
					{Key: "enter", Label: "show", Target: "shop.show", Source: plugin.ActionRow},
					{Key: "a", Label: "add", Target: "shop.add"},
					{Key: "u", Label: "update", Target: "shop.edit", Source: plugin.ActionRow},
					{Key: "x", Label: "remove", Target: "shop.rm", Source: plugin.ActionRow},
					{Key: "n", Label: "void", Target: "shop.void", Source: plugin.ActionRow},
				},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Table{
						Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Order"}},
						Rows:    [][]string{{"1", "first"}, {"2", "second"}},
						Total:   9,
					}, nil
				}},
			{ID: "shop.show", Summary: "one order", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{id, {Name: "lines", Type: plugin.Int, Help: "how many lines"}},
				Run:    said("an order")},
			{ID: "shop.add", Summary: "add an order", Safety: plugin.Write,
				Inputs: []plugin.Field{{Name: "title", Type: plugin.String, Positional: true, Required: true, Help: "t"}},
				Run:    said("added")},
			{ID: "shop.edit", Summary: "change an order", Safety: plugin.Write, Idempotent: true,
				Inputs: []plugin.Field{id, {Name: "title", Type: plugin.String, Help: "t"}},
				Prefill: func(_ context.Context, req plugin.Request) (map[string]any, error) {
					if req.Int("id") == 2 {
						return nil, errors.New("somebody else is changing it")
					}
					return map[string]any{"title": fmt.Sprintf("current-%d", req.Int("id"))}, nil
				},
				Run: said("changed")},
			{ID: "shop.rm", Summary: "remove an order", Safety: plugin.Destructive,
				Inputs: []plugin.Field{id, {Name: "reason", Type: plugin.String, Help: "why"}},
				Run:    said("removed")},
			{ID: "shop.void", Summary: "void an order", Safety: plugin.Destructive,
				Inputs: []plugin.Field{id}, Run: said("voided")},
			{ID: "shop.status", Summary: "how the shop is doing", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{{Name: "region", Type: plugin.String, Help: "where"}},
				Run:    said("well")},
			{ID: "shop.refund", Summary: "refund an order", Safety: plugin.Write,
				Inputs: []plugin.Field{{Name: "id", Type: plugin.Int, Required: true, Help: "which order", Min: 1}},
				Run: func(_ context.Context, req plugin.Request) (view.View, error) {
					if n := req.Int("id"); n > 2 {
						return nil, view.Errorf("shop.refund.unknown", "there is no order %d", n).WithInput("id")
					}
					return view.Text{Body: "refunded"}, nil
				}},
			{ID: "shop.sync", Summary: "sync the shop", Safety: plugin.Write,
				Inputs: []plugin.Field{{Name: "from", Type: plugin.String, Required: true, Help: "from where"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return nil, errors.New("nobody answered")
				}},
			{ID: "shop.ping", Summary: "is it there", Safety: plugin.Read, Run: said("yes")},
		},
	}
}

// shop is the dashboard over shopPlugin with the list and the add as what a
// tile can lead to, and nothing kept yet.
func shop(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", dir+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", dir)
	reg := registry.New()
	if err := reg.Register(shopPlugin()); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "shop.status"}, {ID: "shop.list", With: map[string]any{"team": "tile"}}}}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	return sized.(Model)
}

// kept is what the file has of the runs of m's capabilities, each as
// `capability input=value…`, newest first.
func kept(t *testing.T, m Model) []string {
	t.Helper()
	var out []string
	for _, r := range recent.Runs(m.reg.Capability) {
		c, _ := m.reg.Capability(r.Capability)
		line := r.Capability
		if r.Profile != "" {
			line += "@" + r.Profile
		}
		for _, f := range c.Inputs {
			if v, ok := r.Values[f.Name]; ok {
				line += fmt.Sprintf(" %s=%v", f.Name, v)
			}
		}
		out = append(out, line)
	}
	return out
}

// play presses key and, where that started a run, waits for its answer.
func play(t *testing.T, m Model, key string) Model {
	t.Helper()
	out, cmd := m.Update(pressFor(key))
	return ranOut(t, out.(Model), cmd)
}

// ranOut is m once the run cmd started, if it started one, has answered, and the
// run that answer started in its turn: a write reloads the page it was sent from.
func ranOut(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if m.mode != modeRunning {
		return m
	}
	collect(t, cmd, func(msg tea.Msg) {
		switch msg.(type) {
		case resultMsg, previewMsg:
			out, next := m.Update(msg)
			m = ranOut(t, out.(Model), next)
		}
	})
	if m.mode == modeRunning {
		t.Fatalf("%s is still running", m.current.ID)
	}
	return m
}

// fillBox types text into the box named name of the form on screen.
func fillBox(t *testing.T, m Model, name, text string) Model {
	t.Helper()
	if m.mode != modeForm || m.form == nil {
		t.Fatalf("there is no form to answer %s on: %v", name, m.mode)
	}
	if !m.form.focusField(name) {
		t.Fatalf("the form of %s does not ask for %s", m.form.cap.ID, name)
	}
	return typed(t, m, text)
}

// sendForm submits the form on screen and waits for what it started.
func sendForm(t *testing.T, m Model) Model {
	t.Helper()
	if m.mode != modeForm {
		t.Fatalf("there is no form to send: %v", m.mode)
	}
	return play(t, m, "ctrl+s")
}

// fromSearch opens what query finds first from the dashboard's search bar.
func fromSearch(t *testing.T, m Model, query string) Model {
	t.Helper()
	return play(t, typed(t, press(t, m, "/"), query), "enter")
}

// fromCatalogue opens id from the browse view.
func fromCatalogue(t *testing.T, m Model, id string) Model {
	t.Helper()
	m = press(t, m, "b")
	for i, item := range m.list.Items() {
		if c, ok := item.(capItem); ok && c.c.ID == id {
			m.list.Select(i)
			return play(t, m, "enter")
		}
	}
	t.Fatalf("no %s in the catalogue", id)
	return m
}

// fromList opens the entry of source that says label from the command list.
func fromList(t *testing.T, m Model, label, source string) Model {
	t.Helper()
	open := openList(t, m)
	return play(t, highlight(t, open, entryNamed(t, open, label, source)), "enter")
}

// onTile is m with the tile of id selected.
func onTile(t *testing.T, m Model, id string) Model {
	t.Helper()
	for i, tl := range m.tiles {
		if tl.cap.ID == id {
			m.selected = i
			return m
		}
	}
	t.Fatalf("no tile of %s", id)
	return m
}

// orders is the list of a team's orders, opened by name and answered in its
// form: a page that came from one, and the one run kept so far.
func orders(t *testing.T, m Model) Model {
	t.Helper()
	m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.list"), "team", "ops"))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("the orders did not open: %v", m.mode)
	}
	return m
}

const ordersRun = "shop.list team=ops"

// A run is kept when a person chose the capability by name and answered its
// form, whichever of the ways there is to do both, and with what the form was
// given and nothing it only showed.
func TestARunAPersonChoseByNameAndFilledInIsKept(t *testing.T) {
	for name, tc := range map[string]struct {
		play func(*testing.T, Model) Model
		want []string
	}{
		"from the search bar": {
			func(t *testing.T, m Model) Model { return orders(t, m) },
			[]string{ordersRun},
		},
		"typed as a call into the search bar": {
			func(t *testing.T, m Model) Model { return sendForm(t, fromSearch(t, m, "shop.list team=ops limit=5")) },
			[]string{"shop.list team=ops limit=5"},
		},
		"from the catalogue": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, fromCatalogue(t, m, "shop.add"), "title", "tea"))
			},
			[]string{"shop.add title=tea"},
		},
		"from the command list": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, fromList(t, m, "shop.add", "catalogue"), "title", "tea"))
			},
			[]string{"shop.add title=tea"},
		},
		"typed as a call into the command list": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, play(t, typed(t, openList(t, m), "shop.add title=tea"), "enter"))
			},
			[]string{"shop.add title=tea"},
		},
		"without the secret it was given": {
			func(t *testing.T, m Model) Model {
				m = fillBox(t, fromSearch(t, m, "shop.list"), "team", "ops")
				return sendForm(t, fillBox(t, m, "token", "not kept"))
			},
			[]string{ordersRun},
		},
		"changed on its own page": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, press(t, orders(t, m), "e"), "limit", "9"))
			},
			[]string{"shop.list team=ops limit=9", ordersRun},
		},
		"changed on the page of a read that ran on enter": {
			func(t *testing.T, m Model) Model {
				m = fromSearch(t, m, "shop.status")
				if m.mode != modeResult {
					t.Fatalf("premise: the status did not run on enter: %v", m.mode)
				}
				return sendForm(t, fillBox(t, press(t, m, "e"), "region", "west"))
			},
			[]string{"shop.status region=west"},
		},
		"sent again from the form behind its page": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.add"), "title", "tea"))
				return sendForm(t, fillBox(t, press(t, m, "esc"), "title", "s"))
			},
			[]string{"shop.add title=teas", "shop.add title=tea"},
		},
		"a destructive one, once it is confirmed": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.rm"), "id", "2"))
				if got := kept(t, m); m.mode != modeConfirm || len(got) != 0 {
					t.Fatalf("at the confirmation (%v) %v is kept already", m.mode, got)
				}
				return play(t, m, "enter")
			},
			[]string{"shop.rm id=2"},
		},
		"a destructive one changed at its confirmation": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.rm"), "id", "2"))
				m = sendForm(t, fillBox(t, press(t, m, "e"), "reason", "late"))
				return play(t, m, "enter")
			},
			[]string{"shop.rm id=2 reason=late"},
		},
		"asked in two stages": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.edit"), "id", "1"))
				return sendForm(t, fillBox(t, m, "title", "tea"))
			},
			[]string{"shop.edit id=1 title=current-1tea"},
		},
		"asked again after its record could not be read": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.edit"), "id", "2"))
				if m.mode != modeResult || m.result.err == nil {
					t.Fatalf("premise: the second stage opened: %v", m.mode)
				}
				m = press(t, fillBox(t, press(t, m, "e"), "id", ""), "backspace")
				return sendForm(t, sendForm(t, typed(t, m, "1")))
			},
			[]string{"shop.edit id=1 title=current-1"},
		},
		"back a stage and on again": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.edit"), "id", "1"))
				m = sendForm(t, press(t, m, "esc"))
				return sendForm(t, fillBox(t, m, "title", "tea"))
			},
			[]string{"shop.edit id=1 title=current-1tea"},
		},
		"sent again after a refusal of its answer": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, fromSearch(t, m, "shop.refund"), "id", "3"))
				if got := kept(t, m); m.mode != modeForm || len(got) != 0 {
					t.Fatalf("after the refusal (%v) %v is kept", m.mode, got)
				}
				m = press(t, m, "backspace")
				return sendForm(t, typed(t, m, "2"))
			},
			[]string{"shop.refund id=2"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := tc.play(t, shop(t))
			if m.mode != modeResult || m.result.err != nil {
				t.Fatalf("ended on %v with %v, want the answer", m.mode, m.result.err)
			}
			if got := kept(t, m); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("kept %q, want %q", got, tc.want)
			}
		})
	}
}

// What starts any other way is not kept: the values came from a row or a tile,
// or nobody was asked for any, or they are the ones already kept. A page
// opened by name stays one through its own keys, and nothing it leads to does.
func TestARunNobodyFilledInByNameIsNotKept(t *testing.T) {
	for name, tc := range map[string]struct {
		play func(*testing.T, Model) Model
		want []string
	}{
		"a row's page": {
			func(t *testing.T, m Model) Model { return play(t, orders(t, m), "enter") },
			[]string{ordersRun},
		},
		"a row's form": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, press(t, orders(t, m), "u"), "title", "tea"))
			},
			[]string{ordersRun},
		},
		"a row's removal": {
			func(t *testing.T, m Model) Model {
				m = sendForm(t, fillBox(t, press(t, orders(t, m), "x"), "reason", "late"))
				return play(t, m, "enter")
			},
			[]string{ordersRun},
		},
		"a row's removal, changed at its confirmation": {
			func(t *testing.T, m Model) Model {
				m = play(t, orders(t, m), "n")
				if m.mode != modeConfirm {
					t.Fatalf("premise: voiding a row asked %v first", m.mode)
				}
				return play(t, sendForm(t, press(t, m, "e")), "enter")
			},
			[]string{ordersRun},
		},
		"a row's form, once its record could be read": {
			func(t *testing.T, m Model) Model {
				m = press(t, press(t, orders(t, m), "down"), "u")
				if m.mode != modeResult || m.result.err == nil {
					t.Fatalf("premise: the form of the second row opened: %v", m.mode)
				}
				m = press(t, fillBox(t, press(t, m, "e"), "id", ""), "backspace")
				return sendForm(t, sendForm(t, typed(t, m, "1")))
			},
			[]string{ordersRun},
		},
		"an action of the page that acts on no row": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, press(t, orders(t, m), "a"), "title", "tea"))
			},
			[]string{ordersRun},
		},
		"a row's page, changed": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, press(t, play(t, orders(t, m), "enter"), "e"), "lines", "5"))
			},
			[]string{ordersRun},
		},
		"a row's action from the command list": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, fromList(t, orders(t, m), "update", "row"), "title", "tea"))
			},
			[]string{ordersRun},
		},
		"a tile": {
			func(t *testing.T, m Model) Model { return play(t, onTile(t, m, "shop.list"), "enter") },
			nil,
		},
		"a tile's page, changed": {
			func(t *testing.T, m Model) Model {
				m = play(t, onTile(t, m, "shop.list"), "enter")
				return sendForm(t, fillBox(t, press(t, m, "e"), "limit", "9"))
			},
			nil,
		},
		"a tile's action": {
			func(t *testing.T, m Model) Model {
				return sendForm(t, fillBox(t, press(t, onTile(t, m, "shop.list"), "a"), "title", "tea"))
			},
			nil,
		},
		"a toggle":  {func(t *testing.T, m Model) Model { return play(t, orders(t, m), "V") }, []string{ordersRun}},
		"r":         {func(t *testing.T, m Model) Model { return play(t, orders(t, m), "r") }, []string{ordersRun}},
		"more rows": {func(t *testing.T, m Model) Model { return play(t, orders(t, m), "M") }, []string{ordersRun}},
		"a live refresh": {
			func(t *testing.T, m Model) Model {
				m = orders(t, m)
				for _, msg := range answers(m.refreshInPlace(m.current, map[string]any{"team": "live"}, false)) {
					out, _ := m.Update(msg)
					m = out.(Model)
				}
				return m
			},
			[]string{ordersRun},
		},
		"a read that runs on enter": {func(t *testing.T, m Model) Model { return fromSearch(t, m, "shop.status") }, nil},
		"no inputs":                 {func(t *testing.T, m Model) Model { return fromSearch(t, m, "shop.ping") }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := tc.play(t, shop(t))
			if m.mode != modeResult || m.result.err != nil {
				t.Fatalf("ended on %v with %v, want the answer", m.mode, m.result.err)
			}
			if got := kept(t, m); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("kept %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAFailedRunIsNotKept(t *testing.T) {
	m := sendForm(t, fillBox(t, fromSearch(t, shop(t), "shop.sync"), "from", "west"))
	if m.mode != modeResult || m.result.err == nil {
		t.Fatalf("premise: the sync did not fail: %v", m.mode)
	}
	if got := kept(t, m); len(got) != 0 {
		t.Errorf("kept %q, want nothing", got)
	}
	// A confirmation somebody left is a run nobody made.
	m = sendForm(t, fillBox(t, fromSearch(t, shop(t), "shop.rm"), "id", "2"))
	if m = press(t, m, "esc"); len(kept(t, m)) != 0 {
		t.Errorf("a cancelled removal kept %q", kept(t, m))
	}
}

// A page opened by name is one again when the way back leads to it, whatever
// was opened from it since; and what its own keys make of it stays one.
func TestAPageOpenedByNameIsOneAgainOnTheWayBack(t *testing.T) {
	m := play(t, orders(t, shop(t)), "enter")
	if m.current.ID != "shop.show" {
		t.Fatalf("premise: enter opened %s", m.current.ID)
	}
	m = play(t, m, "esc")
	if m.current.ID != "shop.list" {
		t.Fatalf("premise: esc went to %s", m.current.ID)
	}
	for _, key := range []string{"r", "V", "M"} {
		m = play(t, m, key)
	}
	m = sendForm(t, fillBox(t, press(t, m, "e"), "team", "x"))
	if got := kept(t, m); len(got) != 2 || !strings.HasPrefix(got[0], "shop.list team=opsx") {
		t.Errorf("kept %q, want the changed list first", got)
	}
	// The same view again by some other way is not one opened by name, and the
	// way back leads to what it is now.
	m.byName = false
	m.enterTrail(m.current, map[string]any{"team": "a row's"}, paneRows{})
	if back := play(t, m, "r"); back.byName || back.trail[0].byName {
		t.Error("a list reached from a row is still one opened by name")
	}
}

// What rides along with a form and was asked in none of its boxes is not what
// the person gave: the key a store's session answers with, a page's detail.
func TestOnlyWhatTheFormAskedIsKept(t *testing.T) {
	m := shop(t)
	c, _ := m.reg.Capability("shop.list")
	boxes := c.Inputs[:1]
	form := newCapForm(c, boxes, nil, true, map[string]any{"limit": 7, "detail": true})
	form.byName = true
	keepRun(form, map[string]any{"team": "ops", "limit": 7, "detail": true})("")
	if got := kept(t, m); !reflect.DeepEqual(got, []string{ordersRun}) {
		t.Errorf("kept %q, want what its one box was given", got)
	}
}

// A run is kept under the connection it went to, picked in the form or
// switched on, and one to a connection stated for the occasion is not: that
// connection is gone with the session, so there is nothing to offer it under.
func TestARunIsKeptUnderTheConnectionItWentTo(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	c, _ := m.reg.Capability("db.list")
	form := func(on string) Model {
		nm, _ := m.openByName(c, map[string]any{"schema": "public", profileInput: on})
		return nm.(Model)
	}
	for _, on := range []string{"staging", profileNoneLabel} {
		if got := sendForm(t, form(on)); got.mode != modeResult || got.result.err != nil {
			t.Fatalf("on %q the run ended on %v with %v", on, got.mode, got.result.err)
		}
	}
	if got := kept(t, m); !reflect.DeepEqual(got, []string{"db.list schema=public", "db.list@staging schema=public"}) {
		t.Errorf("kept %q, want one of each connection", got)
	}
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	nm, _ := m.openByName(c, map[string]any{"schema": "public"})
	if got := sendForm(t, nm.(Model)); got.result.err != nil {
		t.Fatal(got.result.err)
	}
	if got := kept(t, m); len(got) != 3 || got[0] != "db.list@prod schema=public" {
		t.Errorf("kept %q, want the one on what is switched on first", got)
	}

	keepRun(form("staging").form, map[string]any{"schema": "adhoc"})(profile.AdHocName)
	if got := kept(t, m); len(got) != 3 {
		t.Errorf("kept %q, want nothing of a connection stated for one call", got)
	}
}

// Moving the picker builds the form again, and it is still the one that was
// opened by name.
func TestMovingThePickerKeepsWhatTheFormWasOpenedFor(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	c, _ := m.reg.Capability("db.list")
	nm, _ := m.openByName(c, map[string]any{"schema": "public"})
	m = nm.(Model)
	moved, _ := m.backToRunForm(m.form, "prod")
	if m = moved.(Model); !m.form.byName {
		t.Error("the form built on the environment picked is no longer one opened by name")
	}
}
