package tui

import (
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// How many rows a list is asked for where nobody said how many: as many as its pane has.

// limitInput is the input that says how many rows a list shows, by the one name every
// built-in gives it, as pageInput is the one that says which of its pages.
const limitInput = "limit"

// paneRows is the rows a run asks for beside what its caller said, and is no part of that:
// `r`, `e`, the title of the page and the run that is kept hold what a person gave, and
// nobody gave this. The zero value asks for nothing, and the list has the rows its limit's
// default says.
type paneRows struct {
	// n is how many, 0 for none.
	n int
	// raised says a person asked for them with M. It goes before a limit the configuration
	// or a profile states, where the rows a pane has room for give way to one.
	raised bool
}

// besidesRows is the lines of the screen that hold no row of a list that fills it: the two
// of the border, the bar under it, the two over the answer (metaLines), the table's heading
// and the line under it that counts its rows.
const besidesRows = 2 + 1 + metaLines + 1 + 1

// rowLimit is the input of c that says how many rows of its answer to show, and whether
// there is one that a pane may raise by itself.
//
// Nothing in a declaration says what a limit counts, so it is told by what the built-ins
// that have one share: it is an Int called `limit` of a read, with a default and a maximum,
// and the keys of c, where it has any, are on the rows of the table that is its whole
// answer. Where they are on a section or on the nodes of a tree, the limit is of one list
// of the page or of each folder in it, and a page that gathers more in full view
// (Detailed) is a list only where such a key says so. A list in pages has none: the third
// page of another size starts on another row.
func rowLimit(c plugin.Capability) (plugin.Field, bool) {
	at := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == limitInput && f.Type == plugin.Int })
	paged := slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == pageInput })
	if at < 0 || paged || c.Safety != plugin.Read {
		return plugin.Field{}, false
	}
	f := c.Inputs[at]
	if whole(f.Default) < 1 || whole(f.Max) < 1 {
		return plugin.Field{}, false
	}
	listed := !c.Detailed
	for _, a := range c.Actions {
		if a.Section != "" || a.Source == plugin.ActionNode {
			return plugin.Field{}, false
		}
		listed = listed || a.Source == plugin.ActionRow
	}
	return f, listed
}

// whole is a number a declaration may give in any of these types, and 0 for none.
func whole(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// rowsFor is what a run of c with values asks for that is not another run of the page on
// screen: the rows the pane has room for, where values say no number.
func (m Model) rowsFor(c plugin.Capability, values map[string]any) paneRows {
	f, ok := rowLimit(c)
	if _, given := values[limitInput]; !ok || given {
		return paneRows{}
	}
	return paneRows{n: max(min(m.height-besidesRows, whole(f.Max)), 0)}
}

// rowsAgain is what the capability on screen is asked for when its page is run another
// time: the rows it had, or those of the pane where that has more room by now.
//
// Never fewer, or a window made smaller would take rows away that had been read, and M
// would hold until the next refresh. And a window alone runs nothing: the page has the rows
// of the pane it was opened on until something runs it.
func (m Model) rowsAgain(values map[string]any) paneRows {
	return m.result.rowsAsked.atLeast(m.rowsFor(m.current, values))
}

// runRaised runs the page on screen again for limit rows, which a person asked for with M.
// Where they had typed a limit it is that one that is raised, as they would have in its
// box, and where they had not it is still none of what they said.
func (m *Model) runRaised(limit int) tea.Cmd {
	if _, typed := m.lastValues[limitInput]; typed {
		m.lastValues = maps.Clone(m.lastValues)
		m.lastValues[limitInput] = limit
		return m.runAgain(m.lastValues)
	}
	return m.runForRows(m.lastValues, paneRows{n: limit, raised: true})
}

// atLeast is r with the rows of room where those are more.
func (r paneRows) atLeast(room paneRows) paneRows {
	r.n = max(r.n, room.n)
	return r
}

// inCall is values with the rows somebody asked for among them, for what holds a call to
// what may be asked and for the call. values are not changed: they are the page's.
func (r paneRows) inCall(values map[string]any) map[string]any {
	if !r.raised {
		return values
	}
	call := make(map[string]any, len(values)+1)
	maps.Copy(call, values)
	call[limitInput] = r.n
	return call
}

// fill is req asking for the rows of the pane, where nobody stated how many: not the
// person, not the configuration, not the profile, and not the connection with the values
// it allows, which the one that is filled in here may be none of.
func (r paneRows) fill(c plugin.Capability, in plugin.Inputs, req plugin.Request) plugin.Request {
	f, ok := rowLimit(c)
	if _, held := in.Fence[f.Config]; !ok || held || r.n <= whole(f.Default) ||
		plugin.Sources(c, in)[limitInput].Layer != plugin.LayerDefault {
		return req
	}
	return req.With(map[string]any{limitInput: r.n})
}
