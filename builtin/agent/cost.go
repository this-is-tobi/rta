// What the AI CLIs spent, where rta already shows their sessions: a row on
// the overview, a column on the session list, a section on a session's page.
// The page with every figure is agent.usage (spend.go); these are its
// glances, priced the same way and from the same tally.
package agent

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const codeSessionCost = "agent.session.cost"

// overviewCost is the overview's row on what the CLIs spent, caught up for a
// glance. A tally that could not be read at all is a row that says so; it
// grades nothing, since what was spent is not something the boundary failed
// at.
func overviewCost(fig spendFigures, err error, tile bool, now time.Time) (activityRow, float64, bool) {
	if fig.tally == nil {
		if err == nil {
			return activityRow{}, 0, false
		}
		return activityRow{Pair: view.Pair{Key: costKey, Value: view.CouldNotRead(err.Error())}, spare: spareCost}, 0, true
	}
	return costRow(tile, fig.tally.Rows(now.AddDate(0, 0, -8)), fig.prices, fig.progress, now)
}

const costKey = "at API price"

// costRow is the overview's row on what the calls the CLIs made this week
// would cost at API list price: today, the week from Monday at midnight on
// now's clock, and on the page the two CLIs that spent most. Its number is
// today's, for a tile's trend. A week with no counted call has no row; one
// whose calls all lack a price says that, and has no number.
//
// It gives way first when the compact answer runs out of room (spare): what
// the CLIs spent is the least of what the overview is for.
func costRow(tile bool, rows []usage.Row, p usage.Prices, prog usage.Progress, now time.Time) (activityRow, float64, bool) {
	y, m, d := now.Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	monday := midnight.AddDate(0, 0, -((int(midnight.Weekday()) + 6) % 7))
	var today, week float64
	byCLI := map[string]float64{}
	var counted, priced, unpriced bool
	ownKeyOnly := true
	for _, r := range rows {
		if r.Hour.Before(monday) || (r.Tokens() == 0 && r.Searches == 0 && r.OwnUSD <= 0) {
			continue
		}
		counted = true
		usd, _, ok := p.Cost(r.Key, r.Hour, r.Counts)
		if !ok {
			unpriced = true
			ownKeyOnly = ownKeyOnly && r.Provider == usage.ProviderOwnKey
			continue
		}
		priced = true
		week += usd
		byCLI[r.CLI] += usd
		if !r.Hour.Before(midnight) {
			today += usd
		}
	}
	if !counted {
		return activityRow{}, 0, false
	}
	row := activityRow{Pair: view.Pair{Key: costKey}, spare: spareCost}
	switch {
	case !priced && ownKeyOnly && tile:
		row.Value = "own key only"
	case !priced && ownKeyOnly:
		row.Value = "own key only — no price set"
	case !priced && tile:
		row.Value = "no price set"
	case !priced:
		row.Value = "no price for the models used — set one under hooks.prices"
	case tile:
		row.Value = "today " + dollars(today) + " · week " + dollars(week)
	default:
		row.Value = "today " + dollars(today) + " · this week " + dollars(week)
		clis := slices.Collect(maps.Keys(byCLI))
		inorder.By(clis, func(a, b string) int {
			return cmp.Or(cmp.Compare(byCLI[b], byCLI[a]), cmp.Compare(a, b))
		})
		var parts []string
		for _, c := range clis[:min(2, len(clis))] {
			parts = append(parts, labelOf(c)+" "+dollars(byCLI[c]))
		}
		row.Value += " — " + strings.Join(parts, " · ")
		if unpriced {
			row.Value += " · some calls have no price"
		}
	}
	switch {
	case prog.Busy:
		row.Value += " · counting"
	case !prog.Done():
		row.Value += fmt.Sprintf(" · counting %d%%", prog.Read*100/prog.Total)
	}
	if !priced {
		return row, 0, true
	}
	row.Figure = "cli_cost_day"
	return row, today, true
}

// sessionSpend is what one session's calls cost.
type sessionSpend struct {
	USD float64
	// counted is a call of the session in the tally; priced one with a price,
	// unpriced one without, and otherUnpriced one without a price that is not
	// on the person's own key: a model rta's table does not have.
	counted, priced, unpriced, otherUnpriced bool
}

// sessionCost is what each session spent, by CLI and the CLI's session id.
func sessionCost(rows []usage.Row, p usage.Prices) map[[2]string]sessionSpend {
	out := map[[2]string]sessionSpend{}
	for _, r := range rows {
		if r.Session == "" || (r.Tokens() == 0 && r.Searches == 0 && r.OwnUSD <= 0) {
			continue
		}
		k := [2]string{r.CLI, r.Session}
		s := out[k]
		s.counted = true
		if usd, _, ok := p.Cost(r.Key, r.Hour, r.Counts); ok {
			s.USD += usd
			s.priced = true
		} else {
			s.unpriced = true
			s.otherUnpriced = s.otherUnpriced || r.Provider != usage.ProviderOwnKey
		}
		out[k] = s
	}
	return out
}

// listCosts is what each listed session spent, and what the figures are short
// of. Every row the tally holds is summed, not those since the first event
// listed: a session resumed today spent what its transcript holds from the
// days before, under the same id.
func listCosts(req plugin.Request, sessions []activity.Session, now time.Time) (map[[2]string]sessionSpend, []view.Error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	fig, err := tallyFor(req, now, pageBudget)
	if fig.tally == nil {
		if err == nil {
			return nil, nil
		}
		return nil, []view.Error{*view.Errorf(codeSessionCost, "what the sessions cost could not be counted: %v", err)}
	}
	var warnings []view.Error
	if !fig.progress.Done() {
		warnings = append(warnings, view.Error{Code: codeSessionCost, Advisory: true,
			Message: fig.progress.Note() + ": the Cost column is what is read so far"})
	}
	return sessionCost(fig.tally.Rows(time.Time{}), fig.prices), warnings
}

// costCell is a session's cost as its list row shows it: "$4.10", "$4.10+"
// when some of its calls have no price, "own key" or "no price" when none
// has, and nothing for a session with nothing counted.
func costCell(s sessionSpend) view.Cell {
	switch {
	case !s.counted:
		return view.Plain("")
	case !s.priced && !s.otherUnpriced:
		return view.Plain("own key")
	case !s.priced:
		return view.Plain("no price")
	case s.unpriced:
		return view.Number(dollars(s.USD)+"+", s.USD)
	}
	return view.Number(dollars(s.USD), s.USD)
}

// usageSections are what a session spent, for its page: what it came to,
// how much of its input was read from the cache, Copilot's credits, and the
// plan's windows when this session is the one that last moved them; then its
// tokens by model, and what its cost went on. A session with nothing counted
// has none of them.
func usageSections(s activity.Session, rows []usage.Row, p usage.Prices, snaps []plans.Snapshot, now time.Time) []view.Section {
	mine := slices.DeleteFunc(slices.Clone(rows), func(r usage.Row) bool { return r.CLI != s.CLI || r.Session != s.ID })
	byModel := spendRows(mine, p, func(k usage.Key) usage.Key {
		return usage.Key{CLI: k.CLI, Model: k.Model, Provider: k.Provider}
	})
	if len(byModel) == 0 {
		return nil
	}
	var sum usage.Counts
	var credits, premium float64
	for _, r := range mine {
		sum.Add(r.Counts)
		credits += float64(r.NanoAIU) / 1e9
		premium += r.Premium
	}
	spent := sessionCost(mine, p)[[2]string{s.CLI, s.ID}]
	var kv view.KeyValue
	cost := costCell(spent).Text
	if spent.priced {
		cost += " at API list price"
	}
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "cost", Value: cost})
	if in := sum.Input + sum.Write5m + sum.Write1h + sum.Read; in > 0 {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "cache hit", Value: percent(float64(sum.Read) * 100 / float64(in))})
	}
	if credits > 0 || premium > 0 {
		var parts []string
		if credits > 0 {
			parts = append(parts, amount(credits, "credit"))
		}
		if premium > 0 {
			parts = append(parts, amount(premium, "premium request"))
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: shortLabelOf(s.CLI), Value: strings.Join(parts, " · ")})
	}
	if line := sessionPlan(s, snaps, now); line != "" {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "plan", Value: line})
	}

	tbl := view.Table{Columns: []view.Column{
		{Name: "Model"},
		{Name: "Input", Kind: view.KindNumber},
		{Name: "Cache Write", Kind: view.KindNumber, Priority: 2},
		{Name: "Cache Read", Kind: view.KindNumber, Priority: 1},
		{Name: "Output", Kind: view.KindNumber},
		{Name: "Cost", Kind: view.KindNumber},
	}}
	for _, m := range byModel {
		model := m.Model
		if m.Provider == usage.ProviderOwnKey {
			model += " (own key)"
		}
		cost := view.Plain("")
		if m.Priced {
			cost = view.Number(dollars(m.USD), m.USD)
		}
		tbl.Add(view.Plain(model), tokenCell(m.Input), tokenCell(m.Write5m+m.Write1h), tokenCell(m.Read), tokenCell(m.Output), cost)
	}
	tbl.Total = len(tbl.Rows)
	out := []view.Section{
		{ID: "usage", Title: "Usage", View: kv},
		{ID: "usage-models", Title: "Usage by model", View: tbl},
	}
	if split, ok := splitSection(spendFigures{prices: p}, mine, false); ok {
		out = append(out, split)
	}
	return out
}

// sessionPlan is the plan's windows as the CLI's newest figures say them,
// when this session is the one that sent them: the windows are the
// account's, and beside another session's page they would read as that
// session's.
func sessionPlan(s activity.Session, snaps []plans.Snapshot, now time.Time) string {
	var newest *plans.Snapshot
	for i, snap := range snaps {
		if snap.CLI == s.CLI && (newest == nil || snap.At.After(newest.At)) {
			newest = &snaps[i]
		}
	}
	if newest == nil || newest.Session != s.ID {
		return ""
	}
	var parts []string
	for _, w := range newest.Windows {
		label := cmp.Or(w.Label, w.Name)
		parts = append(parts, windowLine(planRow{Window: label, Used: w.Used, Left: w.Left, Resets: w.Resets,
			State: w.StateAt(now)}, false, now))
	}
	return strings.Join(parts, " · ")
}
