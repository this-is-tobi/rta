package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Choosing a result's columns: `C` on a table of three columns or more opens a
// picker of its columns, in the table's order: the CLI's --columns, picked
// rather than typed. On a page of several tables it is the cursor's table's,
// the one the highlight, the keys and the count are about, as S is.
//
// **Three states, and two of them chosen.** A column is drawn because the fit
// drew it, because a person asked for it (lens.on), or not at all, because the
// fit had no room for it or a person turned it off (lens.off). The picker ticks
// the columns drawn, and lists one hidden to fit unticked with the words "hidden
// to fit" beside it. Ticking a column that was not drawn asks for it: the render
// draws it whatever the width (cli.ColumnChoice.Require), as records where it
// must. Unticking one that was drawn turns it off. A column the fit drew and
// that stays ticked, and one hidden to fit that stays unticked, are left to the
// fit, so the picker confirmed as it opened changes nothing, turning a column
// off only frees room for the rest, and a wider pane still draws what a
// narrower one hid. Requiring every column left ticked, turning one column off
// a grid too wide for the rest drew the table as records: a view made worse by
// taking a column away. Unticking every column is the table as returned.
//
// **Held as what was asked, not as what was drawn.** A column the answer grows
// later is no column anybody turned off, and is drawn: the toggle that asks a
// list for its kernels adds one.
//
// **What is drawn, and nothing else.** The answer as returned (resultMsg.raw)
// keeps every column, since a row's action reads its cells by column name and a
// column nobody looks at is still the row's: drain reads a host's region with
// the region turned off. `y` copies the columns not turned off (copyInView),
// which is the one reader that follows the choice. A masked column is offered
// like any other: drawn, it draws its mask, which is all the render ever draws
// of it.

// choosableColumns is the fewest columns a table has for C to pick from. Two
// are a name and what it is, and either one alone is a list C has nothing to
// offer.
const choosableColumns = 3

// choosable reports whether v holds a table C picks the columns of.
func choosable(v view.View) bool {
	return slices.ContainsFunc(walkedTables(v), func(p rowCursor) bool { return len(p.table.Columns) >= choosableColumns })
}

// columnsTable is the table C picks the columns of on the result on screen:
// the one the cursor is in, when it has columns enough to pick from.
func (m Model) columnsTable() (rowCursor, bool) {
	if m.result.raw == nil {
		return rowCursor{}, false
	}
	section, ok := m.listHere()
	if !ok {
		return rowCursor{}, false
	}
	p, ok := tableAt(m.result.raw, section)
	return p, ok && len(p.table.Columns) >= choosableColumns
}

// startColumnPick opens the column picker on the cursor's table, ticked on the
// columns the pane draws, and with what the fit left off said beside each.
func (m Model) startColumnPick() (tea.Model, tea.Cmd) {
	p, ok := m.columnsTable()
	if !ok {
		return m, nil
	}
	plan, _, _ := cli.PlanFor(m.result.raw, p.section, m.resultOptions())
	fitted := map[string]string{}
	for _, h := range plan.Hidden {
		fitted[h.Name] = "hidden to fit"
		if h.Empty {
			fitted[h.Name] = "empty"
		}
	}
	asked, off := m.result.lens.askedColumns(p), m.result.lens.offColumns(p)
	var drawn []string
	options := make([]pickOption, len(p.table.Columns))
	for i, c := range p.table.Columns {
		label := textclean.Terminal(c.Name)
		if slices.ContainsFunc(plan.Cols, func(pc cli.PlacedColumn) bool { return pc.Index == i }) || slices.Contains(asked, c.Name) {
			drawn = append(drawn, c.Name)
		} else if why := fitted[label]; why != "" && !slices.Contains(off, c.Name) {
			label += "  " + theme.Subtle.Render(why)
		}
		options[i] = pickOption{label: label, value: c.Name}
	}
	title := "columns to show"
	if len(walkedTables(m.result.raw)) > 1 {
		title += " in " + p.title
	}
	pick := newPickManyForm(pickColumns, title, slices.Clone(drawn), options, m.current, modeResult)
	pick.section, pick.drawn = p.section, drawn
	return m.openPick(pick)
}

// chooseColumns is the picker's answer for the table in section: ticked, the
// columns left ticked, and drawn, the ones the pane drew when it opened. A
// column ticked that was not drawn is asked for, one unticked that was drawn or
// asked for is turned off, and one turned off and left unticked stays off;
// every other is left to the fit. Nothing ticked is the table as returned. The
// cursor stays on its row, and a list that was folded opens, as for a sort.
func (m Model) chooseColumns(section string, ticked, drawn []string) Model {
	p, ok := tableAt(m.result.raw, section)
	if !ok {
		return m
	}
	l := m.result.lens
	asked, off := l.askedColumns(p), l.offColumns(p)
	var on, out []string
	if len(ticked) > 0 {
		for _, c := range p.table.Columns {
			name := c.Name
			switch tick := slices.Contains(ticked, name); {
			case tick && (slices.Contains(asked, name) || !slices.Contains(drawn, name)):
				on = append(on, name)
			case !tick && (slices.Contains(drawn, name) || slices.Contains(off, name)):
				out = append(out, name)
			}
		}
	}
	l.on, l.off = heldWith(l.on, section, on), heldWith(l.off, section, out)
	return m.viewedIn(m.openedByHand(l, section))
}

// heldWith is held with the names under section replaced by names, none
// where names is empty. A copy: a lens is held on the trail too, and a map
// written to in place would change the columns of a list somebody left.
func heldWith(held map[string][]string, section string, names []string) map[string][]string {
	held = maps.Clone(held)
	delete(held, section)
	if len(names) > 0 {
		if held == nil {
			held = map[string][]string{}
		}
		held[section] = names
	}
	if len(held) == 0 {
		return nil
	}
	return held
}

// askedColumns are the columns of p that l asks for, in p's order: the names
// p no longer has are passed over.
func (l lens) askedColumns(p rowCursor) []string {
	return columnsNamed(p, l.on[p.section])
}

// offColumns are the columns of p that l turns off, in p's order: none where
// that would be every column, which a re-run that returns only columns turned
// off does, and which draws the table as returned.
func (l lens) offColumns(p rowCursor) []string {
	off := columnsNamed(p, l.off[p.section])
	if len(off) == len(p.table.Columns) {
		return nil
	}
	return off
}

// columnsNamed are the columns of p that names name, in p's order.
func columnsNamed(p rowCursor, names []string) []string {
	var out []string
	for _, c := range p.table.Columns {
		if slices.Contains(names, c.Name) {
			out = append(out, c.Name)
		}
	}
	return out
}

// keptColumns are the columns of p that l does not turn off, in p's order.
func (l lens) keptColumns(p rowCursor) []string {
	off := l.offColumns(p)
	var kept []string
	for _, c := range p.table.Columns {
		if !slices.Contains(off, c.Name) {
			kept = append(kept, c.Name)
		}
	}
	return kept
}

// columnsOf is the columns l draws of each table of v, as the render narrows
// tables (cli.ColumnChoice): by the key of the section a table is in, "" for a
// table that is the whole answer, the columns not turned off, of which the ones
// asked for are required. nil where l neither turns off nor asks for a column
// of any table, which draws every table as returned.
func (l lens) columnsOf(v view.View) *cli.ColumnChoice {
	if len(l.off) == 0 && len(l.on) == 0 {
		return nil
	}
	var choice *cli.ColumnChoice
	for _, p := range walkedTables(v) {
		asked, off := l.askedColumns(p), l.offColumns(p)
		if len(asked) == 0 && len(off) == 0 {
			continue
		}
		if choice == nil {
			choice = &cli.ColumnChoice{Only: map[string][]string{}, Require: map[string][]string{}}
		}
		choice.Only[p.section], choice.Require[p.section] = l.keptColumns(p), asked
	}
	return choice
}

// columnsSaid is how many columns of its tables l turns off, as the result's
// line says it, "2 columns off", a table named by its title on a page that
// holds more than one; "" for none. Said because a column turned off is not
// named under its table, as one hidden to fit is, and the choice outlives a
// refresh: a list that came back from a drill-down a column short would
// otherwise say nothing of why.
func columnsSaid(v view.View, l lens) string {
	tables := walkedTables(v)
	var said []string
	for _, p := range tables {
		off := l.offColumns(p)
		if len(off) == 0 {
			continue
		}
		s := format.CountOf(len(off), "column") + " off"
		if len(tables) > 1 {
			s = p.title + " › " + s
		}
		said = append(said, s)
	}
	return strings.Join(said, ", ")
}

// copyInView is what `y` copies of the result on screen, and how the flash
// names it: the answer masked (view.Redact), the rows a filter leaves in the
// order they are shown, with the columns not turned off, every value whole. The
// name is "" for the whole answer, and otherwise how much of it went: "8 of 64
// rows, 5 of 8 columns".
//
// What is in view and not the whole answer, as a grid on the web exports the
// rows and columns it shows: the rows were filtered and the columns turned off to
// be left out, and the whole answer is one esc or one C away. A column hidden
// only for the pane's width is copied, since the width is the pane's and not a
// choice. Said in the flash because the copy is no longer the answer, and a paste
// a column short would otherwise be found out later.
func (m Model) copyInView() (view.View, string) {
	v := m.filteredCopy(view.Redact(m.result.raw))
	if m.result.columns != nil {
		v = m.result.columns.Project(v)
	}
	filters := m.listFilters()
	var names []string
	rows, columns := false, false
	for _, p := range walkedLists(m.result.returned) {
		i := slices.IndexFunc(filters, func(f listFilter) bool { return f.section == p.section })
		off := len(m.result.lens.offColumns(p)) > 0
		if i < 0 && !off {
			continue
		}
		name := p.size()
		if i >= 0 {
			name, rows = filters[i].count(), true
		}
		if off {
			columns = true
			name += fmt.Sprintf(", %d of %s", len(m.result.lens.keptColumns(p)), format.CountOf(len(p.table.Columns), "column"))
		}
		names = append(names, name)
	}
	if len(names) < 2 {
		return v, strings.Join(names, "")
	}
	shown := "the rows and columns shown of "
	switch {
	case !columns:
		shown = "the rows shown of "
	case !rows:
		shown = "the columns shown of "
	}
	kind := "table"
	if slices.ContainsFunc(filters, func(f listFilter) bool { return f.tree != nil }) {
		kind = "list"
	}
	return v, shown + format.CountOf(len(names), kind)
}
