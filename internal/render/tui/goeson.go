package tui

import (
	"os"
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentcap "github.com/this-is-tobi/rta/builtin/agent"
	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The waiting calls that a form lets go on.
//
// A grant answers every call that waits for it, and those run at once. A person who opens the
// form on one of them has read that one, and learned of the others from the receipt. So a form
// that issues a grant says over its boxes which calls go on by what is in them, and says it
// anew as they change: a role covers other calls than a time does, and a record fewer.

// issueCapability is the one that issues a role, or all of an environment.
const issueCapability = "grant.issue"

// sayGoesOn puts over the boxes of a form that issues grants what they let on.
//
// In step with the boxes, and not behind them as completions are: ctrl+s takes what is in them
// at that moment, and what stands over them then is what a person agrees to. Asked again only
// when a box changed, or when the queue was read.
func (m Model) sayGoesOn(msg tea.Msg) Model {
	f := m.form
	if m.mode != modeForm || f == nil || !f.final {
		return m
	}
	switch m.current.ID {
	case approveCapability, allowCapability, issueCapability:
	default:
		return m
	}
	f.roleOrTime()
	values := f.values()
	delete(values, guard.PassphraseField.Name)
	if _, read := msg.(waitingMsg); !read && f.goesOnBy != nil && reflect.DeepEqual(values, f.goesOnBy) {
		return m
	}
	f.goesOnBy, f.goesOn = values, m.goesOnBy(values)
	return m
}

// goesOnBy is what a run of the form on values would let on, "" where the run would be refused.
func (m Model) goesOnBy(values map[string]any) string {
	values, verr := m.form.lastsAWhile(values)
	if verr != nil {
		return ""
	}
	c := m.current
	req := plugin.NewRequest(plugin.Resolve(c, m.configFor(c).inputs(plugin.Inputs{Caller: values})), true, false).
		WithSurface(plugin.SurfaceTUI)
	catalog, artifact, refused := m.reg.Capabilities, m.reg.Artifact, m.reg.RefusedBy
	switch {
	case c.ID == approveCapability:
		return agentcap.LetsOn(req, catalog, artifact, refused).Said()
	case c.ID == issueCapability:
		return rtagrant.RoleWouldGoOn(req, catalog, artifact, refused, "").Said()
	case m.form.missed != nil:
		return m.form.missed.WouldGoOn(req, catalog, artifact, refused).Said()
	}
	return rtagrant.AllowWouldGoOn(req, catalog, artifact, refused).Said()
}

// goesOnRows is what the form says of them on rows of width, under above others: how many go on
// whole, and each call on one row, cut at its end, which is the agent's and which the queue has.
// Cut by the count that is never too small (textclean.Cells): a row that a terminal draws as two
// pushes a box out of the window. One with no room for the calls beside a box keeps how many
// they are.
func (m Model) goesOnRows(width, above int) []string {
	if m.form.goesOn == "" {
		return nil
	}
	head, calls, _ := strings.Cut(terminalText(textclean.Terminal(m.form.goesOn)), ":\n")
	rows := func(s string) []string {
		return strings.Split(textclean.Rows(s, width, charset.ASCIIOnly(os.Getenv)), "\n")
	}
	out := rows(head + ":")
	for call := range strings.SplitSeq(calls, "\n") {
		if width > 0 {
			call = textclean.CutCells(call, width)
		}
		out = append(out, theme.Subtle.Render(call))
	}
	if m.height > 0 && m.panelRows(modeForm)-above-len(out)-1 < shownBoxRows {
		out = rows(head)
	}
	return out
}
