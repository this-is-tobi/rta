package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// harbour is a list whose rows open every kind of answer there is, and what ran for them.
type harbour struct {
	ran   []string
	ships []string // the ids the list returns, which a test changes as another person would
	down  bool     // the pages of a ship answer with an error
}

func shipID(i int) string { return fmt.Sprintf("IMO-90741%02d", i) }

var shipNames = []string{"Aurora Borealis", "Cape Fear", "Daybreak", "Evening Star", "Fair Wind", "Golden Hind"}

// list is ship.list as the harbour has it now.
func (h *harbour) list() view.View {
	t := view.Table{Columns: []view.Column{
		{Name: "ID", Role: view.RoleID}, {Name: "Name", Role: view.RoleTitle}, {Name: "Status", Kind: view.KindStatus},
		{Name: "Berth", Priority: 2}, {Name: "Flag", Priority: 3}, {Name: "Manifest", Priority: 4},
	}}
	for i, id := range h.ships {
		t.Add(view.Plain(id), view.Plain(shipNames[i%len(shipNames)]), view.Status("docked", view.GradeOK),
			view.Plain(fmt.Sprintf("north %d", i)), view.Plain("Panama"), view.Plain("containers, 240 of them, for the port of Antwerp"))
	}
	t.Total = len(h.ships)
	return t
}

// ship is ship.show: what is known of one, and its crew, whose rows open too.
func ship(id string) view.View {
	crew := view.Table{Columns: []view.Column{{Name: "Badge", Role: view.RoleID}, {Name: "Sailor", Role: view.RoleTitle}, {Name: "Watch"}}}
	for i, name := range []string{"Ada", "Brook", "Cleo", "Dylan"} {
		crew.Add(view.Plain(fmt.Sprintf("%s-%d", id, i)), view.Plain(name), view.Plain([]string{"day", "night"}[i%2]))
	}
	return view.Sections{Items: []view.Section{
		{Title: "Ship", ID: "ship", View: view.KeyValue{Pairs: []view.Pair{{Key: "id", Value: id}, {Key: "tonnage", Value: "52,000 t, measured at the last survey"}}}},
		{Title: "Crew", ID: "crew", View: crew},
	}}
}

// registry declares ship.list with a key for each kind of answer: enter a page with a list
// and keys of its own, o a log and v a value that is masked elsewhere, neither with any, w
// a page that is asked how it is wanted first, t a write that answers in the footer, x a
// destructive one, B another whose answer is a page, and f one that opens no row; ship.watch, the same list live; ship.codes,
// which reveals; and ship.fleet, a list that is opened from a ship and opens ships.
func (h *harbour) registry(t *testing.T) *registry.Registry {
	t.Helper()
	id := plugin.Field{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "the ship"}
	runs := func(name string, v func(id string) view.View) plugin.Handler {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			said := name
			if req.DryRun {
				said += " dry"
			}
			h.ran = append(h.ran, strings.TrimSpace(said+" "+req.String("id")))
			if h.down && name != "list" {
				return nil, view.Errorf("ship.unreachable", "the harbour does not answer")
			}
			return v(req.String("id")), nil
		}
	}
	page := func(name string) func(string) view.View {
		return func(id string) view.View {
			return view.KeyValue{Pairs: []view.Pair{{Key: name, Value: "of " + id}}}
		}
	}
	row := func(key, label, target string, bare bool) plugin.Action {
		return plugin.Action{Key: key, Label: label, Target: target, Source: plugin.ActionRow, Bare: bare}
	}
	opens := []plugin.Action{row("enter", "show", "ship.show", true), row("o", "log", "ship.log", true),
		row("v", "the key", "ship.key", true), row("w", "weigh", "ship.weigh", false), row("t", "tow", "ship.tow", true),
		row("x", "scuttle", "ship.scuttle", false), row("B", "break up", "ship.break", false), {Key: "f", Label: "tides", Target: "ship.tides"}}
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "ship", Summary: "a harbour", Capabilities: []plugin.Capability{
		{ID: "ship.list", Summary: "The ships in the harbour", Safety: plugin.Read, Idempotent: true, Actions: opens,
			Run: runs("list", func(string) view.View { return h.list() })},
		{ID: "ship.watch", Summary: "The ships in the harbour, as they come", Safety: plugin.Read, Idempotent: true, Live: true, Actions: opens,
			Run: runs("list", func(string) view.View { return h.list() })},
		{ID: "ship.codes", Summary: "the codes of the ships", Safety: plugin.Write, HumanOnly: true, Reveals: true, Actions: opens,
			Run: runs("list", func(string) view.View { return h.list() })},
		{ID: "ship.show", Summary: "a ship and its crew", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{id},
			Actions: []plugin.Action{
				{Key: "enter", Label: "sailor", Target: "ship.sailor", Source: plugin.ActionRow, Section: "crew", Bare: true},
				{Key: "t", Label: "tow", Target: "ship.tow", Source: plugin.ActionSelf, Bare: true},
				{Key: "x", Label: "scuttle", Target: "ship.scuttle", Source: plugin.ActionSelf},
				{Key: "o", Label: "log", Target: "ship.log", Source: plugin.ActionSelf, Bare: true},
				{Key: "n", Label: "its fleet", Target: "ship.fleet", Source: plugin.ActionSelf, Bare: true},
			},
			Run: runs("show", ship)},
		{ID: "ship.fleet", Summary: "the ships of its owner", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{id},
			Actions: []plugin.Action{row("enter", "show", "ship.show", true)},
			Run:     runs("fleet", func(string) view.View { return h.list() })},
		{ID: "ship.sailor", Summary: "a sailor", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{id}, Run: runs("sailor", page("sailor"))},
		{ID: "ship.log", Summary: "the log of a ship", Safety: plugin.Read, Idempotent: true, Inputs: []plugin.Field{id},
			Run: runs("log", func(id string) view.View {
				lines := make([]string, 60)
				for i := range lines {
					lines[i] = fmt.Sprintf("%02d %s nothing to report", i, id)
				}
				return view.Text{Body: strings.Join(lines, "\n")}
			})},
		{ID: "ship.key", Summary: "the key of a ship", Safety: plugin.Write, NeedsGrant: true, Reveals: true, Scope: "id",
			Inputs: []plugin.Field{id}, Run: runs("key", page("key"))},
		{ID: "ship.weigh", Summary: "weigh a ship", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{id, {Name: "unit", Type: plugin.String, Required: true, Help: "what in"}}, Run: runs("weigh", page("weight"))},
		{ID: "ship.tides", Summary: "the tides", Safety: plugin.Read, Idempotent: true, Run: runs("tides", page("tides"))},
		{ID: "ship.tow", Summary: "tow a ship", Safety: plugin.Write, Flash: true, Inputs: []plugin.Field{id},
			Run: runs("tow", func(id string) view.View { return view.Text{Body: "towed " + id} })},
		{ID: "ship.break", Summary: "break up a ship", Safety: plugin.Destructive, Inputs: []plugin.Field{id}, Run: runs("break", page("scrap"))},
		{ID: "ship.scuttle", Summary: "scuttle a ship", Safety: plugin.Destructive, Flash: true, Inputs: []plugin.Field{id},
			Run: runs("scuttle", func(id string) view.View { return view.Text{Body: "scuttled " + id} })},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// inHarbour is ship.list, or another capability of the harbour, over n ships at w by h,
// with nothing run since.
func inHarbour(t *testing.T, capability string, n, w, h int) (*harbour, Model) {
	t.Helper()
	port := &harbour{}
	for i := range n {
		port.ships = append(port.ships, shipID(i))
	}
	m := leafOn(t, port.registry(t), capability, w, h)
	port.ran = nil
	return port, m
}

// ranOnly fails t unless exactly want has run since the last look.
func (h *harbour) ranOnly(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(h.ran, want) {
		t.Fatalf("what ran is %q, want %q", h.ran, want)
	}
	h.ran = nil
}

// onKeys presses each of keys and brings back the answer of whatever a press ran, but no
// tick of a clock: what a live page does by itself is another test's.
func onKeys(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		m = settled(t, m, pressFor(k))
	}
	return m
}

// settled is m after msg and the answer of every run it started, followed until none does.
func settled(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	for m = next.(Model); m.mode == modeRunning; {
		m = landsOn(t, m)
	}
	return m
}

// landsOn is m with the answer of the run under way, made as the run would make it. The run
// itself is not waited for, being among the clocks of its command.
func landsOn(t *testing.T, m Model) Model {
	t.Helper()
	req := plugin.NewRequest(m.lastValues, m.previewing, false)
	v, err := m.current.Run(context.Background(), req)
	var msg tea.Msg = resultMsg{cap: m.current, view: v, err: view.AsError(err, "ship.failed"), seq: m.runSeq}
	if err == nil {
		msg = resultMsg{cap: m.current, view: v, seq: m.runSeq}
	}
	if m.previewing {
		msg = previewMsg{cap: m.current, view: v, seq: m.runSeq}
	}
	next, _ := m.Update(msg)
	return next.(Model)
}

// sides are the two panels of the screen as text, less the bar, and nothing at the right
// where one answer has it all.
func sides(t *testing.T, m Model) (left, right string) {
	t.Helper()
	lines := screenLines(m)
	lines = lines[:len(lines)-barHeight(m)]
	at := m.width
	if m.split() {
		at, _ = m.sideWidths()
	}
	var l, r []string
	for _, line := range lines {
		cells := []rune(line)
		l, r = append(l, string(cells[:min(at, len(cells))])), append(r, string(cells[min(at, len(cells)):]))
	}
	return strings.Join(l, "\n"), strings.Join(r, "\n")
}

func barHeight(m Model) int { return strings.Count(m.footerFor(m.mode), "\n") + 1 }

// besideOn fails t unless the list is at the left with row under its cursor, a page that
// says page at the right, and the keys on the side that keys names.
func besideOn(t *testing.T, m Model, row, page, keys string) {
	t.Helper()
	left, right := sides(t, m)
	if m.mode != modeResult || !m.split() || sideWithKeys(m) != keys || !strings.Contains(marked(left), row) || !strings.Contains(right, page) {
		t.Fatalf("the screen is not the list on %q beside %q with the keys in the %s, but (split %v, in the %s):\n%s",
			row, page, keys, m.split(), sideWithKeys(m), plain(m.View().Content))
	}
}

// aloneOn fails t unless one answer has the screen and says want.
func aloneOn(t *testing.T, m Model, capability, want string) {
	t.Helper()
	left, right := sides(t, m)
	if m.mode != modeResult || m.split() || m.current.ID != capability || strings.TrimSpace(right) != "" || !strings.Contains(left, want) {
		t.Fatalf("%s does not have the screen to itself, saying %q:\n%s", capability, want, plain(m.View().Content))
	}
}

// sideWithKeys is the side that has the keys.
func sideWithKeys(m Model) string {
	if m.beside == nil || !m.beside.list {
		return "list"
	}
	return "page"
}

// marked is the line of a panel that the cursor's mark is on.
func marked(panel string) string {
	for _, line := range strings.Split(panel, "\n") {
		if strings.Contains(line, "▸") {
			return line
		}
	}
	return ""
}
