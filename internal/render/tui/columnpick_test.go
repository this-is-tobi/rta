package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fleetHosts is an inventory's list of hosts: the host each row is keyed on,
// the region it runs in, its state and a note, and with kernels asked the
// kernel each runs as well.
func fleetHosts(kernels bool) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Host", Role: view.RoleID}, {Name: "Region"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"},
	}}
	for i, r := range [][]string{
		{"web-01", "eu-west", "ok", "serves the front page"},
		{"web-02", "eu-north", "warn", "disk at 81%"},
		{"db-01", "us-east", "ok", "primary"},
	} {
		if kernels {
			r = append(slices.Clip(r), fmt.Sprintf("6.8.%d", i))
		}
		t.Rows = append(t.Rows, r)
	}
	if kernels {
		t.Columns = append(t.Columns, view.Column{Name: "Kernel"})
	}
	t.Total = len(t.Rows)
	return t
}

// fleetRegistry declares fleet.host.list, whose rows open a host's page on
// enter and drain the host on x, reading its region, with K asking for the
// kernels too; drained is what the drain was last run with.
func fleetRegistry(t *testing.T, drained *[]string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "fleet", Summary: "fleet", Capabilities: []plugin.Capability{
		{ID: "fleet.host.list", Summary: "list hosts", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "kernels", Type: plugin.Bool, Help: "k"}},
			Actions: []plugin.Action{
				{Key: "enter", Label: "show", Target: "fleet.host.show", Source: plugin.ActionRow, Bare: true},
				{Key: "x", Label: "drain", Target: "fleet.host.drain", Source: plugin.ActionRow},
			},
			Toggles: []plugin.Toggle{{Key: "K", Label: "kernels", Input: "kernels"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				return fleetHosts(req.Bool("kernels")), nil
			}},
		{ID: "fleet.host.show", Summary: "show a host", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Positional: true, Required: true, Help: "h"}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.KeyValue{Pairs: []view.Pair{{Key: "uptime", Value: "12 days"}}}, nil
			}},
		{ID: "fleet.host.drain", Summary: "drain a host", Safety: plugin.Write, Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "host", Type: plugin.String, Positional: true, Required: true, Help: "h"},
				{Name: "region", Type: plugin.String, Positional: true, Required: true, Help: "r"},
			},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*drained = []string{req.String("host"), req.String("region")}
				return view.Text{Body: "drained"}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// hostsOn is fleet.host.list on screen at w by h.
func hostsOn(t *testing.T, drained *[]string, w, h int) Model {
	t.Helper()
	return leafOn(t, fleetRegistry(t, drained), "fleet.host.list", w, h)
}

// pickerOf is the column picker on screen, as drawn.
func pickerOf(t *testing.T, m Model) string {
	t.Helper()
	if m.mode != modePick || m.pick == nil {
		t.Fatalf("no picker is open: mode %v", m.mode)
	}
	return plain(m.pick.form.View())
}

// toggleColumns opens C over the result and toggles the columns named, the
// picker's own keys walking its list of columns, and confirms: a column drawn
// is turned off, and one not drawn asked for.
func toggleColumns(t *testing.T, m Model, columns []string, names ...string) Model {
	t.Helper()
	m = pump(t, m, pressFor("C"))
	pickerOf(t, m)
	for _, c := range columns {
		if slices.Contains(names, c) {
			m = pump(t, m, pressFor("space"))
		}
		m = pump(t, m, pressFor("down"))
	}
	m = pump(t, m, pressFor("enter"))
	if m.mode != modeResult {
		t.Fatalf("the picker did not close on the result: mode %v", m.mode)
	}
	return m
}

var hostColumns = []string{"Host", "Region", "Status", "Note"}

// columnHeadings are the headings the pane draws, in order.
func columnHeadings(m Model) []string {
	for _, line := range strings.Split(plain(m.viewport.GetContent()), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == "HOST" {
			return fields
		}
	}
	return nil
}

// C picks the columns of a table that has three or more, and nowhere else: two
// columns are a name and what it is, with nothing to leave out. On a page of
// several tables it is the cursor's table's.
func TestCIsOfferedOnATableOfThreeColumnsOrMore(t *testing.T) {
	var drained []string
	hosts := hostsOn(t, &drained, 100, 30)
	if keys := plainFooter(hosts); !strings.Contains(keys, "C columns") {
		t.Errorf("a table of four columns does not offer C:\n%s", keys)
	}
	two := psOn(t, func() view.View { return storeListing() }, 100, 30)
	if keys := plainFooter(two); strings.Contains(keys, "C columns") {
		t.Errorf("a table of two columns offers C:\n%s", keys)
	}
	if pressed := pump(t, two, pressFor("C")); pressed.mode != modeResult || pressed.pick != nil {
		t.Errorf("C on a table of two columns opened something: mode %v", pressed.mode)
	}

	page := psOn(t, func() view.View {
		return view.Sections{Items: []view.Section{
			{ID: "procs", Title: "Processes", View: procs(2)},
			{ID: "store", Title: "Store", View: storeListing()},
		}}
	}, 100, 30)
	if keys := plainFooter(page); !strings.Contains(keys, "C columns") {
		t.Errorf("in the processes, a table of three columns, C is not offered:\n%s", keys)
	}
	inStore := pressAll(t, page, keyDown, keyDown)
	if keys := plainFooter(inStore); strings.Contains(keys, "C columns") {
		t.Errorf("in the store's list, a table of two columns, C is offered:\n%s", keys)
	}
}

// The picker lists the table's columns in the table's order, each ticked as it
// is shown: every one before anything is turned off, and after, the ones left.
func TestThePickerTicksTheColumnsShown(t *testing.T) {
	var drained []string
	m := hostsOn(t, &drained, 100, 30)
	picker := pickerOf(t, pump(t, m, pressFor("C")))
	at := -1
	for _, c := range hostColumns {
		i := strings.Index(picker, "✓ "+c)
		if i < at {
			t.Errorf("%s is not ticked, or out of the table's order:\n%s", c, picker)
		}
		at = i
	}
	m = toggleColumns(t, m, hostColumns, "Region", "Note")
	picker = pickerOf(t, pump(t, m, pressFor("C")))
	for _, c := range []string{"✓ Host", "• Region", "✓ Status", "• Note"} {
		if !strings.Contains(picker, c) {
			t.Errorf("the picker does not show %q:\n%s", c, picker)
		}
	}
}

// A column turned off is not drawn, and is not said to be hidden: the person
// chose it. The line over the answer says how many are off. The cells of the
// answer as returned stay whole, every column there.
func TestTurningAColumnOffDrawsTheTableWithoutIt(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, "Region")
	if got := columnHeadings(m); !slices.Equal(got, []string{"HOST", "STATUS", "NOTE"}) {
		t.Errorf("the table is drawn with %q, want HOST STATUS NOTE", got)
	}
	if pane := plain(m.viewport.GetContent()); strings.Contains(pane, "hidden") || strings.Contains(pane, "eu-west") {
		t.Errorf("the column turned off is drawn or said hidden:\n%s", pane)
	}
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "1 column off") {
		t.Errorf("the line over the answer does not say a column is off: %q", meta)
	}
	tbl, _, _ := rowTable(m.result.raw)
	if len(tbl.Columns) != 4 || tbl.Rows[0][1] != "eu-west" {
		t.Errorf("the answer as returned lost the column: %v", tbl.Columns)
	}
}

// Unticking every column is the table as returned, and ticking a column that
// was turned off draws it again.
func TestAnEmptyChoiceIsTheTableAsReturned(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, hostColumns...)
	if got := columnHeadings(m); !slices.Equal(got, []string{"HOST", "REGION", "STATUS", "NOTE"}) {
		t.Errorf("with every column turned off the table is drawn with %q, want all four", got)
	}
	m = toggleColumns(t, m, hostColumns, "Region")
	m = toggleColumns(t, m, hostColumns, "Region")
	if got := columnHeadings(m); !slices.Equal(got, []string{"HOST", "REGION", "STATUS", "NOTE"}) {
		t.Errorf("with Region turned back on the table is drawn with %q, want all four", got)
	}
	if meta := plain(m.resultMeta()); strings.Contains(meta, "column") {
		t.Errorf("the line over the answer still says a column is off: %q", meta)
	}
}

// The columns chosen stay with the result as its order does: through a re-run,
// a live refresh and the way back from a row's page. Another capability's
// answer is drawn whole.
func TestTheColumnsChosenOutliveARerunARefreshAndTheWayBack(t *testing.T) {
	var drained []string
	want := []string{"HOST", "STATUS", "NOTE"}
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, "Region")

	m = pump(t, m, pressFor("r"))
	if got := columnHeadings(m); m.mode != modeResult || !slices.Equal(got, want) {
		t.Errorf("after a re-run the table is drawn with %q, want %q", got, want)
	}
	m = pump(t, m, resultMsg{cap: m.current, view: fleetHosts(false), live: true})
	if got := columnHeadings(m); !slices.Equal(got, want) {
		t.Errorf("after a live refresh the table is drawn with %q, want %q", got, want)
	}
	m = pump(t, m, pressFor("enter"))
	if m.current.ID != "fleet.host.show" {
		t.Fatalf("enter opened %q, want the host's page", m.current.ID)
	}
	m = pump(t, m, pressFor("esc"))
	if got := columnHeadings(m); m.current.ID != "fleet.host.list" || !slices.Equal(got, want) {
		t.Errorf("back from the host's page the table is drawn with %q, want %q", got, want)
	}

	other := m.current
	other.ID = "fleet.host.other"
	elsewhere := pump(t, m, resultMsg{cap: other, view: fleetHosts(false)})
	if got := columnHeadings(elsewhere); !slices.Equal(got, []string{"HOST", "REGION", "STATUS", "NOTE"}) {
		t.Errorf("another capability's answer is drawn with %q, want all four", got)
	}
}

// A column a toggle adds is shown: what the person turned off is what is
// held, and not what was shown, so a column they never saw is not turned off
// by it. A column a re-run no longer returns is let go of.
func TestAColumnAToggleAddsIsShown(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 120, 30), hostColumns, "Region")
	m = pump(t, m, pressFor("K"))
	if got := columnHeadings(m); !slices.Equal(got, []string{"HOST", "STATUS", "NOTE", "KERNEL"}) {
		t.Errorf("with kernels asked the table is drawn with %q, want HOST STATUS NOTE KERNEL", got)
	}
	m = pump(t, m, resultMsg{cap: m.current, view: view.Table{
		Columns: []view.Column{{Name: "Host", Role: view.RoleID}, {Name: "Status"}, {Name: "Note"}},
		Rows:    [][]string{{"web-01", "ok", "serves the front page"}},
	}, live: true})
	if got := columnHeadings(m); !slices.Equal(got, []string{"HOST", "STATUS", "NOTE"}) {
		t.Errorf("an answer without the column turned off is drawn with %q", got)
	}
}

// A row's action reads the row as returned, a column turned off included: the
// drain reads the host's region, which is not on the screen.
func TestARowActionReadsAColumnTurnedOff(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, "Region")
	m = pressAll(t, m, keyDown)
	acted, cmd := m.Update(pressFor("x"))
	if am := acted.(Model); am.current.ID != "fleet.host.drain" {
		t.Fatalf("x ran %q, want the drain", am.current.ID)
	}
	drain(t, cmd)
	if !slices.Equal(drained, []string{"web-02", "eu-north"}) {
		t.Errorf("the drain ran with %v, want web-02 in eu-north", drained)
	}
}

// y copies what is in view: the columns shown, in the rows' order, every value
// whole and a masked one masked, and the flash says how much that is. With no
// choice it says what it always said.
func TestYCopiesTheColumnsShownAndSaysSo(t *testing.T) {
	stdin := fakeClipboard(t)
	secret := strings.Repeat("s3", 4) + "-host-token"
	page := func() view.View {
		t := fleetHosts(false)
		t.Columns = append(t.Columns, view.Column{Name: "Token"})
		for i := range t.Rows {
			t.Rows[i] = append(slices.Clip(t.Rows[i]), secret)
		}
		t.Redacted = []string{"Token"}
		return t
	}
	m := psOn(t, page, 100, 30)
	next, cmd := m.Update(pressFor("y"))
	if got := settleCopy(t, next.(Model), cmd).flash; got != "copied as JSON" {
		t.Errorf("with no choice the flash says %q, want copied as JSON", got)
	}

	m = toggleColumns(t, m, append(slices.Clone(hostColumns), "Token"), "Region", "Status")
	next, cmd = m.Update(pressFor("y"))
	if got := settleCopy(t, next.(Model), cmd).flash; got != "copied 3 rows, 3 of 5 columns as JSON" {
		t.Errorf("with two columns off the flash says %q, want copied 3 rows, 3 of 5 columns as JSON", got)
	}
	raw, err := os.ReadFile(stdin)
	if err != nil {
		t.Fatal(err)
	}
	copied := string(raw)
	for _, gone := range []string{"Region", "eu-west", "Status", secret} {
		if strings.Contains(copied, gone) {
			t.Errorf("the copy holds %q:\n%s", gone, copied)
		}
	}
	for _, kept := range []string{"Host", "Note", "serves the front page", view.Mask} {
		if !strings.Contains(copied, kept) {
			t.Errorf("the copy lacks %q:\n%s", kept, copied)
		}
	}
	if strings.Index(copied, `"Host"`) > strings.Index(copied, `"Note"`) {
		t.Errorf("the copy's columns are out of the table's order:\n%s", copied)
	}
}

// A copy the system clipboard could not take says how much went to the
// terminal, as the copy that worked says how much was copied.
func TestYSaysHowMuchWentToTheTerminalAlone(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, "Note")
	t.Setenv("PATH", t.TempDir())
	next, cmd := m.Update(pressFor("y"))
	if got := settleCopy(t, next.(Model), cmd).flash; !strings.HasPrefix(got, "sent 3 rows, 3 of 4 columns to the terminal as JSON") {
		t.Errorf("flash = %q, want how much was sent to the terminal", got)
	}
}

// The line under a table that names the columns it left off for the width says
// how to see them, and never a key that is not offered: C is not on a table
// whose columns left off hold nothing.
func TestTheHiddenNoteSaysHowToSeeTheColumns(t *testing.T) {
	wide := func() view.View {
		t := view.Table{Columns: []view.Column{
			{Name: "Host", Role: view.RoleID}, {Name: "Region"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"},
			{Name: "Owner"}, {Name: "Rack"}, {Name: "Kernel"}, {Name: "Uptime"},
		}}
		for i := range 3 {
			t.Rows = append(t.Rows, []string{fmt.Sprintf("web-%02d", i), "eu-west-1a", "ok", "a note on the host",
				"platform-team", "r12-u04", "6.8.0-45-generic", "12 days"})
		}
		return t
	}
	m := psOn(t, wide, 80, 30)
	pane := plain(m.viewport.GetContent())
	if !strings.Contains(pane, "hidden to fit") || !strings.Contains(pane, "space shows the row whole") {
		t.Errorf("the hidden note does not say space shows the row whole:\n%s", pane)
	}
	empty := func() view.View {
		return view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Size"}}, Rows: [][]string{{"a", ""}, {"b", ""}}}
	}
	pane = plain(psOn(t, empty, 48, 30).viewport.GetContent())
	if !strings.Contains(pane, "hidden to fit") || strings.Contains(pane, "C picks") {
		t.Errorf("a table C is not offered on says C picks its columns:\n%s", pane)
	}
}

// What a list did with each field of a row, which a reader of the row asks of
// its plan (cli.PlanFor), says a column turned off is not drawn, and the plan's
// columns still name the table as returned.
func TestAColumnTurnedOffIsHiddenInThePlanOfTheList(t *testing.T) {
	var drained []string
	m := toggleColumns(t, hostsOn(t, &drained, 100, 30), hostColumns, "Region")
	plan, tbl, ok := cli.PlanFor(m.result.raw, "", m.resultOptions())
	if !ok {
		t.Fatal("no plan for the list")
	}
	var placed []int
	for _, c := range plan.Cols {
		placed = append(placed, c.Index)
	}
	if !slices.Equal(placed, []int{0, 2, 3}) {
		t.Errorf("the plan places columns %v, want 0, 2 and 3 of the table as returned", placed)
	}
	if got := plan.Fate(tbl, 0, 1); got != cli.FateHidden {
		t.Errorf("Region's fate is %v, want hidden", got)
	}
	if got := plan.Fate(tbl, 0, 2); got != cli.FateWhole {
		t.Errorf("Status's fate is %v, want whole", got)
	}
}

// wideHosts is an inventory of ten columns, more than an 80-column pane holds
// in a grid: there it hides Owner, Kernel and Image, the ones its plugin
// ranks as the first to give up.
func wideHosts() view.View {
	t := view.Table{Columns: []view.Column{
		{Name: "Host", Role: view.RoleID}, {Name: "Region"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"},
		{Name: "Owner", Priority: 2}, {Name: "Rack", Priority: 1}, {Name: "Kernel", Priority: 3}, {Name: "Uptime"},
		{Name: "Image", Priority: 4}, {Name: "Zone", Priority: 1},
	}}
	for i := range 3 {
		t.Rows = append(t.Rows, []string{fmt.Sprintf("web-%02d", i), "eu-west-1a", "ok", "a note on the host",
			"platform-team", "r12-u04", "6.8.0-45-generic", "12 days", "registry.example/web:1.4.2", "zone-b"})
	}
	t.Total = 3
	return t
}

var wideColumns = []string{"Host", "Region", "Status", "Note", "Owner", "Rack", "Kernel", "Uptime", "Image", "Zone"}

// planOf is the plan the pane draws the result's one table with, and the names
// of the columns it draws, in order, and of those it hides to fit.
func planOf(t *testing.T, m Model) (cli.Plan, []string, []string) {
	t.Helper()
	plan, tbl, ok := cli.PlanFor(m.result.raw, "", m.resultOptions())
	if !ok {
		t.Fatal("no plan for the list")
	}
	var drawn, hidden []string
	for _, c := range plan.Cols {
		drawn = append(drawn, tbl.Columns[c.Index].Name)
	}
	for _, h := range plan.Hidden {
		hidden = append(hidden, h.Name)
	}
	return plan, drawn, hidden
}

// Turning one column off a grid too wide for the pane leaves a grid: taking a
// column away frees room for the others and never makes the table records.
// What is still too wide is hidden to fit, as it was.
func TestTurningOneColumnOffKeepsAGrid(t *testing.T) {
	m := psOn(t, wideHosts, 80, 30)
	if plan, _, hidden := planOf(t, m); plan.Layout != cli.LayoutGrid || len(hidden) < 2 {
		t.Fatalf("at 80 the table is %v hiding %v, want a grid hiding some", plan.Layout, hidden)
	}
	m = toggleColumns(t, m, wideColumns, "Note")
	plan, drawn, hidden := planOf(t, m)
	if plan.Layout != cli.LayoutGrid {
		t.Errorf("with Note off the table is drawn as %v, want a grid", plan.Layout)
	}
	if slices.Contains(drawn, "Note") || slices.Contains(hidden, "Note") {
		t.Errorf("Note, turned off, is drawn %v or said hidden %v", drawn, hidden)
	}
	if len(hidden) == 0 || !strings.Contains(plain(m.viewport.GetContent()), "hidden to fit") {
		t.Errorf("nothing is said hidden to fit at 80: drawn %v", drawn)
	}
}

// A column hidden to fit is in the picker unticked, and says so; ticking it
// asks for it, and it is drawn, the table drawn as records if it must be. The
// hint under the table promises that.
func TestTickingAColumnHiddenToFitDrawsIt(t *testing.T) {
	m := psOn(t, wideHosts, 80, 30)
	_, _, hidden := planOf(t, m)
	asked := hidden[0]
	picker := pickerOf(t, pump(t, m, pressFor("C")))
	if !strings.Contains(picker, "• "+asked+"  hidden to fit") {
		t.Errorf("%s, hidden to fit, is not in the picker unticked and said hidden:\n%s", asked, picker)
	}
	m = toggleColumns(t, m, wideColumns, asked)
	_, drawn, hidden := planOf(t, m)
	if !slices.Contains(drawn, asked) || slices.Contains(hidden, asked) {
		t.Errorf("%s, asked for, is drawn %v and hidden %v", asked, drawn, hidden)
	}
}

// The picker confirmed as it opened changes nothing: no column is asked for
// or turned off, and the pane is drawn as it was.
func TestConfirmingThePickerUnchangedChangesNothing(t *testing.T) {
	m := psOn(t, wideHosts, 80, 30)
	before := plain(m.viewport.GetContent())
	m = toggleColumns(t, m, wideColumns)
	if m.result.lens.on != nil || m.result.lens.off != nil || m.result.columns != nil {
		t.Errorf("confirming the picker unchanged left a choice: on %v, off %v", m.result.lens.on, m.result.lens.off)
	}
	if after := plain(m.viewport.GetContent()); after != before {
		t.Errorf("the pane changed:\n%s\nwas\n%s", after, before)
	}
}

// A pane made wider after a column is turned off draws the columns that were
// hidden to fit: nothing but the column turned off was given up for good.
func TestWideningAfterAChoiceShowsWhatWasHiddenToFit(t *testing.T) {
	m := toggleColumns(t, psOn(t, wideHosts, 80, 30), wideColumns, "Note")
	m = pump(t, m, tea.WindowSizeMsg{Width: 240, Height: 30})
	_, drawn, hidden := planOf(t, m)
	want := slices.DeleteFunc(slices.Clone(wideColumns), func(c string) bool { return c == "Note" })
	if !slices.Equal(drawn, want) || len(hidden) > 0 {
		t.Errorf("at 240 the table is drawn %v hiding %v, want %v", drawn, hidden, want)
	}
}

// columnsListed are the columns a picker's rows name, ticked or not.
func columnsListed(picker string) []string {
	var listed []string
	for _, c := range wideColumns {
		if strings.Contains(picker, "✓ "+c) || strings.Contains(picker, "• "+c) {
			listed = append(listed, c)
		}
	}
	return listed
}

// The picker on a short pane lists what the pane has room for and scrolls to
// the rest, and the pane growing back lists every column again: a list huh cut
// stays cut unless it is measured again. The field is read and not the form,
// which huh redraws from the field at the next message it is given.
func TestThePickerGrowsBackWithThePane(t *testing.T) {
	m := pump(t, psOn(t, wideHosts, 80, 12), pressFor("C"))
	if got := columnsListed(pickerOf(t, m)); len(got) == 0 || len(got) == len(wideColumns) {
		t.Errorf("on a pane of 12 rows the picker lists %v, want some of the columns and not all:\n%s", got, pickerOf(t, m))
	}
	m = pump(t, m, tea.WindowSizeMsg{Width: 80, Height: 40})
	if got := columnsListed(plain(m.pick.list.field.View())); len(got) != len(wideColumns) {
		t.Errorf("grown to 40 rows the picker lists %v:\n%s", got, plain(m.pick.list.field.View()))
	}
}

// A column asked for and a column turned off are both held through a re-run.
func TestWhatWasAskedForAndTurnedOffOutlivesARerun(t *testing.T) {
	reg := leafRegistry(t, wideHosts, func() view.View { return procs(1) })
	m := leafOn(t, reg, "demo.ps", 80, 30)
	_, _, hidden := planOf(t, m)
	asked := hidden[0]
	m = toggleColumns(t, m, wideColumns, asked, "Note")
	m = pump(t, m, pressFor("r"))
	_, drawn, hidden := planOf(t, m)
	if !slices.Contains(drawn, asked) || slices.Contains(drawn, "Note") || slices.Contains(hidden, "Note") {
		t.Errorf("after a re-run the table is drawn %v hiding %v, want %s and not Note", drawn, hidden, asked)
	}
}
