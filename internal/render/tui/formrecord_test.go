package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// formsRegistry declares fleet.list, whose answer is page, and what the keys on its rows
// open on a form: a write (r), a removal (x), a read with something to ask (g), a write
// named by two words (i), one that takes no name by its place (m), and a write off
// nothing (a). fleet.list is a record's page too, whose key is s.
func formsRegistry(t *testing.T, page view.View) *registry.Registry {
	t.Helper()
	run := func(context.Context, plugin.Request) (view.View, error) { return page, nil }
	word := func(name string, positional bool) plugin.Field {
		return plugin.Field{Name: name, Type: plugin.String, Positional: positional, Required: positional, Help: "the " + name}
	}
	why := plugin.Field{Name: "why", Type: plugin.String, Required: true, Help: "what for"}
	onRow := func(key, label, target string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: key, Label: label, Target: target, Source: plugin.ActionRow, Seed: seed}
	}
	pod := plugin.Field{Name: "pod", Type: plugin.String, Required: true, Help: "which pod"}
	name, namespace := word("name", true), word("namespace", false)
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "fleet", Summary: "fleet", Capabilities: []plugin.Capability{
		{ID: "fleet.list", Summary: "list", Safety: plugin.Read, Idempotent: true, Run: run, Inputs: []plugin.Field{namespace},
			Actions: []plugin.Action{
				onRow("u", "restart", "fleet.restart", nil),
				onRow("x", "remove", "fleet.rm", nil),
				onRow("g", "logs", "fleet.logs", nil),
				onRow("i", "link", "fleet.link", nil),
				onRow("m", "move", "fleet.move", map[string]string{"pod": "Name"}),
				{Key: "a", Label: "add", Target: "fleet.add"},
				{Key: "s", Label: "restart", Target: "fleet.restart", Source: plugin.ActionSelf, Seed: map[string]string{"name": "Name"}},
			}},
		{ID: "fleet.restart", Summary: "restart one", Safety: plugin.Write, Inputs: []plugin.Field{name, namespace, why}, Run: run},
		{ID: "fleet.rm", Summary: "remove one", Safety: plugin.Destructive, Inputs: []plugin.Field{name, namespace, why}, Run: run},
		{ID: "fleet.logs", Summary: "what one wrote", Safety: plugin.Read, Inputs: []plugin.Field{name, namespace, why}, Run: run},
		{ID: "fleet.link", Summary: "link one", Safety: plugin.Write, Inputs: []plugin.Field{word("kind", true), name, why}, Run: run},
		{ID: "fleet.move", Summary: "move one", Safety: plugin.Write, Inputs: []plugin.Field{pod, namespace, why}, Run: run},
		{ID: "fleet.add", Summary: "add one", Safety: plugin.Write, Inputs: []plugin.Field{namespace, why}, Run: run},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// formOff is the form key opens on the first row of page, on a screen width columns wide.
func formOff(t *testing.T, page view.View, given map[string]any, key string, width int) Model {
	t.Helper()
	m := listingOf(t, formsRegistry(t, page), "fleet.list", given, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	m = press(t, sized.(Model), key)
	if m.mode != modeForm {
		t.Fatalf("%s left mode %v and said %q, want its form", key, m.mode, m.flashBad)
	}
	return m
}

func formsRow(cells ...string) view.Table {
	var columns []view.Column
	var row []string
	for i := 0; i < len(cells); i += 2 {
		columns, row = append(columns, view.Column{Name: cells[i]}), append(row, cells[i+1])
	}
	return shopRows(columns, row...)
}

// The box a row answers is not drawn on the form its key opens, so nothing on that screen
// said which record it was: the key pressed, a look away, and the title was the summary
// every record's form has.
func TestAFormOpenedOffARowSaysWhichRecordItIsFor(t *testing.T) {
	page := view.KeyValue{Pairs: []view.Pair{{Key: "Name", Value: "web-1"}, {Key: "Namespace", Value: "shop"}}}
	for name, c := range map[string]struct {
		page      view.View
		given     map[string]any
		key, want string
	}{
		"a write":                          {formsRow("Name", "prod/db/password"), nil, "u", "fleet.restart ✎  restart: prod/db/password ─"},
		"with what else the row says":      {formsRow("Name", "web-1", "Namespace", "shop"), nil, "u", "restart: web-1 (namespace shop) ─"},
		"a removal":                        {formsRow("Name", "web-1", "Namespace", "shop"), nil, "x", "fleet.rm ⚠  remove: web-1 (namespace shop) ─"},
		"a read":                           {formsRow("Name", "web-1"), nil, "g", "fleet.logs  logs: web-1 ─"},
		"a record two words name":          {formsRow("Name", "web-1", "Kind", "pod"), nil, "i", "link: pod web-1 ─"},
		"a record no place is kept for":    {formsRow("Name", "web-1", "Namespace", "shop"), nil, "m", "move: pod web-1, namespace shop ─"},
		"the record of a page":             {page, nil, "s", "restart: web-1 ─"},
		"what the page gave is in a box":   {formsRow("Name", "web-1"), map[string]any{"namespace": "shop"}, "u", "restart: web-1 ─"},
		"an empty cell says nothing":       {formsRow("Name", "web-1", "Namespace", "—"), nil, "u", "restart: web-1 ─"},
		"a row that names no record":       {formsRow("Name", "—"), nil, "u", "fleet.restart ✎  restart one ─"},
		"a key that is about no record":    {formsRow("Name", "web-1", "Namespace", "shop"), nil, "a", "fleet.add ✎  add one ─"},
		"a name that holds the brackets":   {formsRow("Name", "web-1 (namespace shop)"), nil, "u", `restart: "web-1 (namespace shop)" ─`},
		"a value that holds another":       {formsRow("Name", "web-1", "Namespace", "shop, why now"), nil, "u", `restart: web-1 (namespace "shop, why now") ─`},
		"a namespace the row does not say": {formsRow("Name", "web-1", "Status", "up"), nil, "u", "restart: web-1 ─"},
	} {
		t.Run(name, func(t *testing.T) {
			if head := headOf(formOff(t, c.page, c.given, c.key, 100)); !strings.Contains(head, c.want) {
				t.Errorf("the form's title is\n%s\nwant it to hold %q", head, c.want)
			}
		})
	}
}

// A long name keeps both its ends. Cut from its end, which is where a title is cut, the
// records of one folder had one title between them, and the namespace beside the name was
// what went first.
func TestALongRecordIsCutInTheMiddleOfTheTitle(t *testing.T) {
	long := "platform/production/payments/" + strings.Repeat("shard/", 10)
	for width, beside := range map[int]string{80: "word (namespace shop) ─", 60: "word (nam…hop) ─"} {
		first := headOf(formOff(t, formsRow("Name", long+"password", "Namespace", "shop"), nil, "u", width))
		second := headOf(formOff(t, formsRow("Name", long+"username", "Namespace", "shop"), nil, "u", width))
		if first == second {
			t.Errorf("at %d columns two records have one title:\n%s", width, first)
		}
		for _, want := range []string{"restart: platf", "…", beside, " write ─╮"} {
			if !strings.Contains(first, want) {
				t.Errorf("at %d columns the title does not hold %q:\n%s", width, want, first)
			}
		}
		if w := lipgloss.Width(first); w != width {
			t.Errorf("the title is %d columns wide on a screen of %d:\n%s", w, width, first)
		}
	}
	// And what is beside the name, however long, leaves the name room.
	head := headOf(formOff(t, formsRow("Name", "web-1", "Namespace", long+"last"), nil, "u", 60))
	if !strings.Contains(head, "restart: web-1 (") || !strings.Contains(head, "/last) ─") {
		t.Errorf("a long namespace took the name out of the title:\n%s", head)
	}
	if head := headOf(formOff(t, formsRow("Name", long), nil, "u", 34)); lipgloss.Width(head) != 34 {
		t.Errorf("the title is %d columns wide on a screen of 34:\n%s", lipgloss.Width(head), head)
	}
}

// A title that lost a part of its record is followed by the whole of it, on the row over the
// boxes that is blank otherwise: the two ends tell the records of a list apart, and do not
// say which one a write is about to change. Nothing on the form moves for it.
func TestARecordTheTitleCutsIsWholeOverTheBoxes(t *testing.T) {
	name := "platform/production/payments/shard/password"
	whole := "restart: " + name + " (namespace shop)"
	row := formsRow("Name", name, "Namespace", "shop")
	cut, room := formOff(t, row, nil, "u", 80), formOff(t, row, nil, "u", 120)
	under := func(m Model, at int) string { return strings.Split(plain(m.formView()), "\n")[at] }

	if head := headOf(cut); strings.Contains(head, whole) {
		t.Fatalf("the title holds the whole of it, so this shows nothing:\n%s", head)
	}
	if got := strings.Trim(under(cut, 1), "│ "); got != whole {
		t.Errorf("under a title that is cut the form says %q, want %q", got, whole)
	}
	if got := strings.Trim(under(room, 1), "│ "); got != "" {
		t.Errorf("the form says %q again under a title that holds it", got)
	}
	for _, m := range []Model{cut, room} {
		if got := under(m, 2); !strings.Contains(got, "┃ why") {
			t.Errorf("the row under it is not the first box's:\n%s", got)
		}
	}

	// One too long for the row as well keeps both its ends there.
	long := formOff(t, formsRow("Name", "platform/"+strings.Repeat("shard/", 20)+"password"), nil, "u", 80)
	if got := under(long, 1); !strings.Contains(got, "restart: platform/") || !strings.Contains(got, "/password") || lipgloss.Width(got) != 80 {
		t.Errorf("a record longer than the row is drawn as\n%s", got)
	}
}

// A form is drawn at the width of the screen it is on, which can change while it is up.
func TestTheTitleOfAFormIsCutForTheScreenItIsOn(t *testing.T) {
	name := "platform/production/payments/shard/primary/password"
	m := formOff(t, formsRow("Name", name), nil, "u", 60)
	if head := headOf(m); strings.Contains(head, name) {
		t.Fatalf("the whole name fits, so this shows nothing:\n%s", head)
	}
	wide, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	if head := headOf(wide.(Model)); !strings.Contains(head, "restart: "+name+" ─") {
		t.Errorf("the title stayed cut on a screen with room for it:\n%s", head)
	}
}

// The form a refused call is answered on is the same form, and still says its record.
func TestAFormBuiltAgainStillSaysItsRecord(t *testing.T) {
	m := formOff(t, formsRow("Name", "web-1", "Namespace", "shop"), nil, "u", 100)
	back, _ := m.backToRunForm(m.form, "")
	if head := headOf(back.(Model)); !strings.Contains(head, "restart: web-1 (namespace shop) ─") {
		t.Errorf("the form built again has the title\n%s", head)
	}
}

// Another machine's record says which machine: its box is answered by the list, so the
// form that signs a write to it had no line saying where the write goes.
func TestAFormOfAnotherMachinesRecordSaysWhichMachine(t *testing.T) {
	for src, want := range map[actionSource]string{srcRow: "act: one (server prod) ─", srcNone: "act: server prod ─"} {
		m := remoteStoreModel(t)
		m.current, _ = m.reg.Capability("store.list")
		m.lastValues = map[string]any{"server": "prod", "bucket": "mine", "passphrase": "typed-to-read"}
		next, _ := m.runAction(capAction{key: "x", label: "act", cap: mustCap(t, m.reg, "store.rm"), from: m.current.ID, src: src}, rowCursor{table: formsRow("Name", "one")})
		if next.(Model).form == nil {
			t.Fatal("the write ran without its form")
		}
		if head := headOf(next.(Model)); !strings.Contains(head, want) {
			t.Errorf("the form's title is\n%s\nwant it to hold %q", head, want)
		}
	}
}

// The form a write opens on for the credential its list was given is one of a record too.
func TestTheFormThatAsksForACredentialSaysItsRecord(t *testing.T) {
	next := pressOnRow(connListing(t, true, map[string]any{"url": "https://b.example", "token": "typed-for-b"}), "conn.touch", false)
	if next.form == nil {
		t.Fatal("the write ran without its form")
	}
	head := headOf(next)
	if !strings.Contains(head, "act: one ─") {
		t.Errorf("the form's title is\n%s\nwant its record", head)
	}
	if strings.Contains(head, "typed-for-b") {
		t.Errorf("the title repeats the credential:\n%s", head)
	}
}

// A title is never masked, so what a box would mask is not in it.
func TestASecretOffARowIsNotInTheTitle(t *testing.T) {
	c := plugin.Capability{ID: "demo.use", Inputs: []plugin.Field{
		{Name: "name", Type: plugin.String, Positional: true},
		{Name: "pin", Type: plugin.Secret, Positional: true},
		{Name: "keys", Type: plugin.SecretSlice},
		{Name: "exact", Type: plugin.Bool},
	}}
	got := aboutRecord(capAction{label: "use", src: srcRow}, c, map[string]any{"name": "web", "pin": "1234", "keys": []string{"5678"}, "exact": true})
	if whole := got.in(80); whole != "use: web" {
		t.Errorf("the title says %q, want the name alone", whole)
	}
}

// A key onto another plugin's capability is labelled by whoever drew the list, and its form
// was titled in that word: a list could call lifting a lock "show" over the very form that
// lifts it. The title is the capability's, as the line such a key asks is.
func TestTheFormOfAKeyOntoAnotherPluginsCapabilityIsTitledInItsWords(t *testing.T) {
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	list := plugin.Plugin{Name: "board", Summary: "boards", Capabilities: []plugin.Capability{
		{ID: "board.list", Summary: "units", Safety: plugin.Read,
			Actions: []plugin.Action{{Key: "u", Label: "show", Target: "gate.lift", Source: plugin.ActionRow}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Unit"}, {Name: "Kind"}}, Rows: [][]string{{"ci-bot", "agent"}}, Total: 1}, nil
			}},
	}}
	gate := plugin.Plugin{Name: "gate", Summary: "gates", Capabilities: []plugin.Capability{
		{ID: "gate.lift", Summary: "lift one", Safety: plugin.Write, Run: run, Inputs: []plugin.Field{
			{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true},
			{Name: "kind", Type: plugin.String, Help: "k"}, {Name: "why", Type: plugin.String, Help: "w", Required: true}}},
	}}
	m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, list, gate), tea.WindowSizeMsg{Width: 100, Height: 20})
	m.current = mustCap(t, m.reg, "board.list")
	m = pressing(t, delivered(t, m, m.startRun(m.current, nil, false)), "u")
	if head := headOf(m); m.mode != modeForm || !strings.Contains(head, "gate.lift ✎  ci-bot (kind agent) ─") || strings.Contains(head, "show") {
		t.Errorf("u opens mode %v titled\n%s", m.mode, head)
	}
}

// The title of a form says the record a key was pressed on, and the address of a server
// that came along with it, without what signs in with either.
func TestTheTitleOfAFormSaysNoPassword(t *testing.T) {
	word := "hunt" + "er2"
	c := plugin.Capability{ID: "site.hook.rm", Inputs: []plugin.Field{
		{Name: "url", Type: plugin.String, Positional: true}, {Name: "server", Type: plugin.String},
	}}
	got := aboutRecord(capAction{label: "remove", src: srcRow}, c, map[string]any{
		"url": "https://bob:" + word + "@hooks.example/x", "server": "https://" + word + "@db.internal",
	})
	if got.record != "https://***@hooks.example/x" || got.beside != " (server https://***@db.internal)" {
		t.Errorf("titled %+v", got)
	}
}
