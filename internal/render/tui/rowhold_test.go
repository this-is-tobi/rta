package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The row a refresh holds the cursor on is the row as its data names it: its
// id where its table declares one, its title where it declares none, and its
// place where nothing names it. It used to be its first cell, which is the id
// of a process list and the title of a list of notes, and is neither on a list
// of deploys led by the service each one shipped, where every row of one
// service shares it.

// deploysOf is a list of deploys of one service, keyed on an id that is not its
// first column: the first cell names no deploy apart from the others.
func deploysOf(ids ...string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Service"}, {Name: "ID", Role: view.RoleID}}}
	for _, id := range ids {
		t.Rows = append(t.Rows, []string{"api", id})
	}
	t.Total = len(t.Rows)
	return t
}

// agedServices is a list read by its title, behind an age that every refresh
// changes, with no id.
func agedServices(rows ...[2]string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Age"}, {Name: "Name", Role: view.RoleTitle}}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r[0], r[1]})
	}
	t.Total = len(t.Rows)
	return t
}

// unnamed is a list whose rows nothing names: no id, and a blank title.
func unnamed(seen ...string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Note"}, {Name: "Seen"}}}
	for _, s := range seen {
		t.Rows = append(t.Rows, []string{"", s})
	}
	t.Total = len(t.Rows)
	return t
}

const leftSaid = "left the list on refresh; this is the row now in its place"

func TestARefreshHoldsTheCursorsRowByItsID(t *testing.T) {
	m := psOn(t, func() view.View { return deploysOf("dep_03", "dep_02", "dep_01") }, 100, 20)
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "", 1, "dep_02")
	m = answer(t, m, "demo.ps", deploysOf("dep_04", "dep_03", "dep_02", "dep_01"))
	standsOn(t, m, "", 1, "dep_02")
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("the row the cursor was on is still listed, and the bar says it left:\n%s", bar)
	}
}

func TestARefreshHoldsTheCursorsRowByItsTitleWhereItHasNoID(t *testing.T) {
	m := psOn(t, func() view.View {
		return agedServices([2]string{"2m", "web"}, [2]string{"5m", "api"}, [2]string{"9m", "db"})
	}, 100, 20)
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "", 1, "api")
	m = answer(t, m, "demo.ps", agedServices([2]string{"1m", "cache"}, [2]string{"3m", "web"}, [2]string{"6m", "api"}, [2]string{"10m", "db"}))
	standsOn(t, m, "", 1, "api")
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("the row the cursor was on is still listed, and the bar says it left:\n%s", bar)
	}
}

// The row is found by what names it as the answer sent it, and the notice is
// drawn: a list that masks the column says the row went without its name.
func TestTheNoticeOfARowThatLeftIsMaskedAsItsListIs(t *testing.T) {
	masked := func(ids ...string) view.Table {
		t := deploysOf(ids...)
		t.Redacted = []string{"ID"}
		return t
	}
	m := psOn(t, func() view.View { return masked("dep_03", "dep_02", "dep_01") }, 120, 20)
	m = answer(t, pressAll(t, m, keyDown), "demo.ps", masked("dep_03", "dep_01"))
	standsOn(t, m, "", 1, "dep_01")
	if bar := barOf(m); !strings.Contains(bar, view.Mask+" "+leftSaid) || strings.Contains(bar, "dep_02") {
		t.Errorf("the notice of a row whose id its list masks reads:\n%s", bar)
	}
}

// A row nothing names is held by its place, and its going is not said: there
// is no telling it went rather than moved, nor anything to call it by.
func TestARefreshHoldsARowNothingNamesByItsPlace(t *testing.T) {
	m := psOn(t, func() view.View { return unnamed("a", "b", "c") }, 100, 20)
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "", 1, "b")
	m = answer(t, m, "demo.ps", unnamed("z", "a", "b", "c"))
	standsOn(t, m, "", 1, "a")
	m = answer(t, m, "demo.ps", unnamed("z"))
	standsOn(t, m, "", 1, "z")
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("a row nothing names was said to have left:\n%s", bar)
	}
}

// A refresh that no longer lists the cursor's row puts it on the row now in
// its place, which the next key acts on, and says so in the warning colour
// until the cursor moves: a live list's next tick, which finds the row the
// cursor is now on, does not take it away before it is read.
func TestARowThatLeftIsSaidUntilTheCursorMoves(t *testing.T) {
	m := psOn(t, func() view.View { return deploysOf("dep_05", "dep_04", "dep_03", "dep_02", "dep_01") }, 100, 20)
	m = pressAll(t, m, keyDown, keyDown)
	standsOn(t, m, "", 1, "dep_03")
	gone := deploysOf("dep_05", "dep_04", "dep_02", "dep_01")
	m = answer(t, m, "demo.ps", gone)
	standsOn(t, m, "", 1, "dep_02")
	want := "dep_03 " + leftSaid
	if bar := barOf(m); !strings.Contains(bar, "⚠ "+want) {
		t.Fatalf("the bar does not say the row left:\n%s", bar)
	}
	if got, warn := fgBefore(t, m.footerFor(modeResult), "⚠"), colourOf(t, theme.WarnText); got != warn {
		t.Errorf("the notice is drawn in %s, want the warning colour %s", got, warn)
	}
	m = answer(t, m, "demo.ps", gone)
	if bar := barOf(m); !strings.Contains(bar, want) {
		t.Errorf("a refresh that found the cursor's row took the notice away:\n%s", bar)
	}
	m = pressAll(t, m, keyDown)
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("the notice outlived the cursor's move:\n%s", bar)
	}
	m = pressAll(t, m, keyUp)
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("the notice came back with the cursor:\n%s", bar)
	}
}

// The name is cut as the table cuts its column: an id keeps both its ends, so
// the one named is told from the ids minted beside it.
func TestTheNameOfARowThatLeftIsCutAsItsColumnIs(t *testing.T) {
	const long = "01JD4X8Q6R2V9T3K5M7N0P1A2B"
	m := psOn(t, func() view.View { return deploysOf("01JD4X8Q6R2V9T3K5M7N0P1A2C", long, "01JD4X8Q6R2V9T3K5M7N0P1A2A") }, 80, 20)
	m = pressAll(t, m, keyDown)
	m = answer(t, m, "demo.ps", deploysOf("01JD4X8Q6R2V9T3K5M7N0P1A2C", "01JD4X8Q6R2V9T3K5M7N0P1A2A"))
	bar := barOf(m)
	line := ""
	for l := range strings.SplitSeq(bar, "\n") {
		if strings.Contains(l, leftSaid) {
			line = l
		}
	}
	if line == "" || strings.Contains(line, long) || !strings.Contains(line, "01JD4X") || !strings.Contains(line, "…0P1A2B "+leftSaid) {
		t.Errorf("the id that left is not cut at its middle to fit the line:\n%s", bar)
	}
}

// rolledBack is demo.deploys over ids, whose rows x rolls back, a write that
// takes the row away and answers in the footer, and enter opens, a page of
// its own.
func rolledBack(t *testing.T, ids *[]string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.deploys", Summary: "deploys", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{
				{Key: "x", Label: "roll back", Target: "demo.rollback", Source: plugin.ActionRow, Bare: true},
				{Key: "enter", Label: "show", Target: "demo.show", Source: plugin.ActionRow, Bare: true},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) { return deploysOf(*ids...), nil }},
		{ID: "demo.rollback", Summary: "roll back", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				id := req.String("id")
				*ids = slices.DeleteFunc(*ids, func(s string) bool { return s == id })
				return view.Text{Body: "rolled back " + id}, nil
			}},
		{ID: "demo.show", Summary: "show", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return procs(1), nil }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// The reload after a write of the person's own does not say the row the write
// took away left: the footer says what the write did, and the row went by
// their hand.
func TestARowTheirOwnWriteTookAwayIsNotSaidToHaveLeft(t *testing.T) {
	ids := []string{"dep_03", "dep_02", "dep_01"}
	m := leafOn(t, rolledBack(t, &ids), "demo.deploys", 100, 20)
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "", 1, "dep_02")
	m = pump(t, m, pressFor("x"))
	standsOn(t, m, "", 1, "dep_01")
	if bar := barOf(m); !strings.Contains(bar, "rolled back dep_02") || strings.Contains(bar, leftSaid) {
		t.Errorf("the reload after the write does not say what the write did, or says the row it took away left:\n%s", bar)
	}
}

// The way back from a row's page runs the list again, and a row that went
// while its page was open is said as a refresh says it: the cursor comes back
// to another row than the one opened.
func TestARowThatLeftWhileItsPageWasOpenIsSaidOnTheWayBack(t *testing.T) {
	ids := []string{"dep_03", "dep_02", "dep_01"}
	m := leafOn(t, rolledBack(t, &ids), "demo.deploys", 100, 20)
	m = pressAll(t, m, keyDown)
	m = pump(t, m, pressFor("enter"))
	if m.current.ID != "demo.show" {
		t.Fatalf("enter opened %q, want the row's page", m.current.ID)
	}
	ids = []string{"dep_03", "dep_01"}
	m = pump(t, m, pressFor("esc"))
	standsOn(t, m, "", 1, "dep_01")
	if bar := barOf(m); !strings.Contains(bar, "dep_02 "+leftSaid) {
		t.Errorf("the way back does not say the row opened left:\n%s", bar)
	}
}

// A row's key that asks first, or that is refused before it runs, puts another
// page over the list, and the list comes back as it was left whatever was
// answered there: the row it was asked about under the cursor, in the order and
// with the columns chosen. A destructive key cancelled put the cursor on the
// first row, and the next key acted on that one.
func TestAListAskedFromComesBackAsItWasLeft(t *testing.T) {
	left := func(t *testing.T) Model {
		m := deploysOn(t, 12, 100, 40)
		m = m.sortResult(tableOrder{column: "ID"})
		m = toggleColumns(t, m, []string{"ID", "Service", "Status"}, "Status")
		m = pressAll(t, m, keyHome, keyDown, keyDown, keyDown)
		standsOn(t, m, "", 0, relayID(8))
		return m
	}
	for name, away := range map[string]func(*testing.T, Model) Model{
		"cancelled at its question": func(t *testing.T, m Model) Model {
			m = pump(t, m, pressFor("x"))
			if m.mode != modeConfirm {
				t.Fatalf("x left the screen %v, want its question", m.mode)
			}
			return pump(t, m, pressFor("esc"))
		},
		"answered": func(t *testing.T, m Model) Model {
			return pump(t, pump(t, m, pressFor("x")), pressFor("enter"))
		},
		"refused before it ran": func(t *testing.T, m Model) Model {
			c, _ := m.reg.Capability("relay.show")
			refused, _ := m.formError(c, nil, view.Errorf("relay.refused", "no such deploy"))
			return pump(t, refused.(Model), pressFor("esc"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := left(t)
			back := away(t, m)
			if back.mode != modeResult || back.current.ID != "relay.deploys" {
				t.Fatalf("the way back is %s in mode %v, want the list", back.current.ID, back.mode)
			}
			standsOn(t, back, "", 0, relayID(8))
			if back.result.lens.order != m.result.lens.order || slices.Contains(columnHeadings(back), "STATUS") {
				t.Errorf("the list came back in order %+v with the columns %v, want %+v without the one turned off",
					back.result.lens.order, columnHeadings(back), m.result.lens.order)
			}
			if bar := barOf(back); strings.Contains(bar, leftSaid) {
				t.Errorf("the row is still listed, and the bar says it left:\n%s", bar)
			}
		})
	}
}

// warned is t with a warning, which opens a write's answer as a page.
func warned(t view.Table) view.Table {
	t.Warnings = []view.Error{*view.Errorf("relay.partial", "one pod did not answer")}
	return t
}

// What a destructive call answers is not its preview read again: a page of rows
// opens on its first, whatever row the preview, or the list it was asked from,
// stood on.
func TestAnAnswerIsNotItsPreviewReadAgain(t *testing.T) {
	m := pressAll(t, deploysOn(t, 12, 100, 40), keyDown, keyDown)
	asked := send(t, m, "x")
	shown, _ := asked.Update(previewMsg{cap: asked.current, view: procs(6), seq: asked.runSeq})
	next, _ := shown.(Model).Update(resultMsg{cap: asked.current, view: warned(procs(6))})
	if done := next.(Model); done.mode != modeResult || done.row != 0 {
		t.Errorf("the answer opens in mode %v on row %d, want the result on its first", done.mode, done.row)
	}
}

// toggledDeploys is demo.deploys with two toggles: O asks for the older deploys,
// another list of the same shape, and P for a page of the deploys beside a
// table of processes, another shape.
func toggledDeploys(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.deploys", Summary: "deploys", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "older", Type: plugin.Bool, Help: "o"},
				{Name: "page", Type: plugin.Bool, Help: "p"},
			},
			Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "demo.show", Source: plugin.ActionRow, Bare: true}},
			Toggles: []plugin.Toggle{{Key: "O", Label: "older", Input: "older"}, {Key: "P", Label: "as a page", Input: "page"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				switch {
				case req.Bool("page"):
					return view.Sections{Items: []view.Section{
						{ID: "deploys", Title: "Deploys", View: deploysOf("dep_03", "dep_02", "dep_01")},
						{ID: "procs", Title: "Processes", View: procs(3)},
					}}, nil
				case req.Bool("older"):
					return deploysOf("dep_02", "dep_01"), nil
				}
				return deploysOf("dep_05", "dep_04", "dep_03"), nil
			}},
		{ID: "demo.show", Summary: "show", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return procs(1), nil }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// A toggle asks the list something else: the rows it answers are not the rows
// that were there a moment ago, and none of them left on a refresh. It opens
// on its first row, as it always did, and says nothing of the row that was
// first before.
func TestAToggleSaysNoRowLeft(t *testing.T) {
	m := leafOn(t, toggledDeploys(t), "demo.deploys", 100, 20)
	m = pressAll(t, m, keyDown, keyDown)
	standsOn(t, m, "", 1, "dep_03")
	m = pump(t, m, pressFor("O"))
	standsOn(t, m, "", 1, "dep_02")
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("a toggle said a row left:\n%s", bar)
	}
}

// A toggle that turns a table into a page of tables opens on the page's first
// row, as it opens a table of the same shape: the list the cursor was in is
// not on the page by its name, which is no reason to send the cursor to the
// page's last row.
func TestAToggleToAnotherShapeOpensOnItsFirstRow(t *testing.T) {
	m := leafOn(t, toggledDeploys(t), "demo.deploys", 100, 30)
	m = pressAll(t, m, keyDown, keyDown)
	m = pump(t, m, pressFor("P"))
	standsOn(t, m, "deploys", 1, "dep_03")
	if bar := barOf(m); strings.Contains(bar, leftSaid) {
		t.Errorf("a toggle said a row left:\n%s", bar)
	}
	m = pump(t, m, pressFor("P"))
	standsOn(t, m, "", 1, "dep_05")
}
