package agent

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// costliestSection is the sessions that cost the most, whose rows open one: five of them, and
// ten with detail.
const (
	costliestSection = "sessions"
	costliestRows    = 5
	costliestDetail  = 10
)

// costliest names the sessions of rows that cost the most, the dearest first. A few of them are
// most of what a month costs, and the session list is no way to find them: it goes by time, holds
// what the hooks reported and nothing else, and its Cost is a session's whole one, whatever part
// of it was spent since the page's --since.
//
// The shares are of Spend's total, as the split's are (pricedRows), so that calls no session is
// known for are missing from the rows and not from what the rows are a share of.
func costliest(fig spendFigures, rows []usage.Row, now time.Time, detail bool) (view.Section, bool) {
	type session struct {
		activity.Session
		projects      map[string]float64
		calls, tokens int64
		usd           float64
	}
	rows, without := pricedRows(fig, rows, detail)
	var total float64
	var found []*session
	at := map[[2]string]*session{}
	for _, r := range rows {
		usd, _, priced := fig.prices.Cost(r.Key, r.Hour, r.Counts)
		if !priced {
			continue
		}
		total += usd
		if r.Session == "" {
			continue
		}
		key := [2]string{r.CLI, r.Session}
		s := at[key]
		if s == nil {
			s = &session{Session: activity.Session{CLI: r.CLI, ID: r.Session}, projects: map[string]float64{}}
			at[key] = s
			found = append(found, s)
		}
		s.projects[projectName(r.Project)] += usd
		s.calls, s.tokens, s.usd = s.calls+r.Calls, s.tokens+r.Tokens(), s.usd+usd
		if r.Hour.After(s.Last) {
			s.Last = r.Hour
		}
	}
	if total <= 0 || len(found) == 0 {
		return view.Section{}, false
	}
	inorder.By(found, func(a, b *session) int {
		return cmp.Or(cmp.Compare(b.usd, a.usd), cmp.Compare(a.CLI, b.CLI), cmp.Compare(a.ID, b.ID))
	})
	all := make([]activity.Session, len(found))
	for i, s := range found {
		all[i] = s.Session
	}
	limit := costliestRows
	if detail {
		limit = costliestDetail
	}
	limit = min(limit, len(found))
	refs := refsOf(all[:limit], all)
	tbl := view.Table{Total: len(found), Columns: []view.Column{
		{Name: "Session", Role: view.RoleID},
		{Name: "CLI", Priority: 2},
		{Name: "Project", Role: view.RoleTitle},
		{Name: "Calls", Kind: view.KindNumber, Priority: 3},
		{Name: "Tokens", Kind: view.KindNumber, Priority: 4},
		{Name: "Cost", Kind: view.KindNumber},
		{Name: "Share", Kind: view.KindPercent},
		{Name: "Last Call", Kind: view.KindTimestamp, Priority: 1},
	}}
	for i, s := range found[:limit] {
		id := refs[i]
		if detail {
			id = s.ID
		}
		// The totals are kept by the hour, and a session at work now was last heard "44m
		// ago" by the start of its hour.
		last := "this hour"
		if now.Sub(s.Last) >= time.Hour {
			last = format.RelativeAt(s.Last, now)
		}
		tbl.Add(view.Plain(id), view.Plain(shortLabelOf(s.CLI)), view.Plain(orDash(dearestOf(s.projects))),
			view.Number(thousands(s.calls), float64(s.calls)), tokenCell(s.tokens),
			view.Number(dollars(s.usd), s.usd), shareCell(s.usd, total),
			view.Time(last, s.Last))
	}
	return view.Section{ID: costliestSection, Title: "Sessions that cost the most" + withoutPrice(without), View: tbl}, true
}

// dearestOf is the name most of the cost went to, and the first of two as dear.
func dearestOf(usd map[string]float64) string {
	best := ""
	for name, spent := range usd {
		if best == "" || spent > usd[best] || spent == usd[best] && name < best {
			best = name
		}
	}
	return best
}

// fromHistory is the page of a session that the record of what the hooks reported does not have,
// as far as its CLI's own history tells it: where it ran, when, and what it spent. The usage page
// names such sessions, those from before the hooks were put in or after the record let go of
// them, and a row that opened on "no session in the record" had shown the figure it was opened
// for. false when name starts no session of the history, or more than one.
func fromHistory(req plugin.Request, name string, now time.Time) (view.View, bool) {
	if name == "" {
		return nil, false
	}
	fig, _ := tallyFor(req, now, pageBudget)
	if fig.tally == nil {
		return nil, false
	}
	rows := fig.tally.Rows(time.Time{})
	type key struct{ cli, id string }
	var whole, begun []key
	for _, r := range rows {
		if k := (key{r.CLI, r.Session}); r.Session == name && !slices.Contains(whole, k) {
			whole = append(whole, k)
		} else if strings.HasPrefix(r.Session, name) && !slices.Contains(begun, k) {
			begun = append(begun, k)
		}
	}
	if len(whole) == 0 {
		whole = begun
	}
	if len(whole) != 1 {
		return nil, false
	}
	s := activity.Session{CLI: whole[0].cli, ID: whole[0].id}
	projects := map[string]float64{}
	for _, r := range rows {
		if r.CLI != s.CLI || r.Session != s.ID {
			continue
		}
		projects[projectName(r.Project)] += float64(r.Calls)
		if s.Started.IsZero() || r.Hour.Before(s.Started) {
			s.Started = r.Hour
		}
		if r.Hour.After(s.Last) {
			s.Last = r.Hour
		}
	}
	snaps, _ := plans.Load(paths.Data()) // the plan line is left out when they cannot be read
	spent := usageSections(s, rows, fig.prices, snaps, now)
	if len(spent) == 0 {
		return nil, false
	}
	label := labelOf(s.CLI)
	head := label
	if project := dearestOf(projects); project != "" {
		head += " in " + project
	}
	head += " · " + format.ClockAt(s.Started, now)
	if s.Last.After(s.Started) {
		head += " to " + endOf(s, now)
	}
	head += ", to the hour\n" +
		"from " + label + "'s own history: the hooks' record holds nothing of it, so what it did is not known here. The record keeps " +
		daysOf(kept()) + " of what `rta hook install` has the AI CLIs report"
	if req.Bool("detail") {
		head += "\nsession " + s.ID
	}
	return view.Sections{Items: append([]view.Section{{ID: "session", Title: "The session", View: view.Text{Body: head}}}, spent...)}, true
}
