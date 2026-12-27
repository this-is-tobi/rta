// Spend: what the AI CLIs' calls would have cost at API list price, from the
// tokens their own histories hold (internal/usage), and how much of a Copilot
// allowance this month's credits took. The figures are the histories'; the
// dollars are rta's table's, or a person's own hooks.prices, and the page
// says which.
package agent

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	codeUsageSince    = "agent.usage.since"
	codeUsageCLI      = "agent.usage.cli"
	codeUsageNoPrice  = "agent.usage.no_price"
	codeUsageCounting = "agent.usage.counting"
	codeUsageLong     = "agent.usage.long"
	codeUsageTally    = "agent.usage.tally"
	codeUsageHistory  = "agent.usage.history"
)

// Budgets of a catch-up. A page drawn once can wait for a first reading of a
// year of history, which takes seconds; one the dashboard redraws every few
// seconds reads for a second at a time, newest first, says how far it got,
// and lets a catch-up that finished stand for a while before listing every
// history file again.
//
// The overview is a glance even at a terminal: it waits two seconds and says
// how far it got, and the page it points to is the one that waits.
const (
	pageBudget   = 20 * time.Second
	glanceBudget = 2 * time.Second
	liveBudget   = time.Second
	liveEvery    = 15 * time.Second
)

// refusalShown is how long after its window reset a refusal is still shown:
// the evening of the afternoon a limit was hit, not the weeks after.
const refusalShown = 24 * time.Hour

// spendFigures is what the page is drawn from: the tally once caught up, how
// far it got, the prices to apply and the allowances a person stated.
type spendFigures struct {
	tally     *usage.Tally
	progress  usage.Progress
	prices    usage.Prices
	allowance map[string]config.Allowance
}

// tallyFor catches the tally up on the CLIs' history, for wait at most, or
// for the dashboard's second. The error is the catch-up's; the figures hold
// what it got.
func tallyFor(req plugin.Request, now time.Time, wait time.Duration) (spendFigures, error) {
	if req.Surface() == plugin.SurfaceTUI {
		return catchUp(now, liveBudget, liveEvery)
	}
	return catchUp(now, wait, 0)
}

// catchUp catches the tally up for budget at most, with rta's configuration
// and the CLIs' homes as this machine has them; every is usage.Options'.
func catchUp(now time.Time, budget, every time.Duration) (spendFigures, error) {
	keep := activity.DefaultRetention().Keep
	var h config.Hooks
	if cfg, err := config.Load(); err == nil {
		keep = hook.Retention(cfg).Keep
		h = cfg.TrustedHooks()
	}
	usageKeep, allowance, over := h.Usage()
	o := usage.Options{Budget: budget, Every: every, Keep: keep, UsageKeep: usageKeep, Now: now}
	t, p, err := usage.CatchUp(paths.Data(), usage.RootsIn(hook.HostEnv()), o)
	return spendFigures{tally: t, progress: p, prices: usage.NewPrices(over), allowance: allowance}, err
}

// spendRow is what the calls of one group spent, and what that cost.
type spendRow struct {
	usage.Key
	usage.Counts
	USD float64
	// Priced is every call of the group priced: a group with one call
	// without a price has no total, since one priced at nothing would read
	// as a saving.
	Priced  bool
	Applied usage.Applied
}

// spendRows sums rows by what group keeps of their keys, prices each, and
// sorts the costliest first. Rows that hold nothing to price, Copilot's
// credit rows, are left out: they are the plans section's.
func spendRows(rows []usage.Row, prices usage.Prices, group func(usage.Key) usage.Key) []spendRow {
	at := map[usage.Key]int{}
	var out []spendRow
	for _, r := range rows {
		if !holdsSpend(r.Counts) {
			continue
		}
		k := group(r.Key)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, spendRow{Key: k, Priced: true})
		}
		s := &out[i]
		s.Add(r.Counts)
		usd, applied, priced := prices.Cost(r.Key, r.Hour, r.Counts)
		if !priced {
			s.Priced = false
			continue
		}
		s.USD += usd
		s.Applied = applied
	}
	inorder.By(out, func(a, b spendRow) int {
		return cmp.Or(
			cmp.Compare(b.cost(), a.cost()),
			cmp.Compare(b.Tokens(), a.Tokens()),
			cmp.Compare(a.CLI, b.CLI),
			cmp.Compare(a.Model, b.Model),
			cmp.Compare(a.Provider, b.Provider),
			cmp.Compare(a.Project, b.Project),
		)
	})
	return out
}

// spendGroup is how the Spend table groups rows: by CLI, model and
// provider, and under detail by project and tier too.
func spendGroup(detail bool) func(usage.Key) usage.Key {
	return func(k usage.Key) usage.Key {
		k.Session = ""
		if !detail {
			k.Project, k.Tier = "", ""
		}
		return k
	}
}

// holdsSpend says c is something to price: tokens, searches or a figure of
// the CLI's own. Copilot's credit rows hold none, and are the plans'.
func holdsSpend(c usage.Counts) bool {
	return c.Tokens() > 0 || c.Searches > 0 || c.OwnUSD > 0
}

func (s spendRow) cost() float64 {
	if !s.Priced {
		return -1
	}
	return s.USD
}

// spendFilter is the page's cli and project inputs as a test on a key.
type spendFilter struct {
	cli     string
	project string
}

func (f spendFilter) keeps(k usage.Key) bool {
	if f.cli != "" && k.CLI != f.cli {
		return false
	}
	return f.project == "" || strings.EqualFold(projectName(k.Project), f.project)
}

// spentSince says some of r's hour is in the window that starts at since. The hour that ends
// as it starts has none of it there.
func spentSince(r usage.Row, since time.Time) bool { return r.Hour.Add(time.Hour).After(since) }

// projectName is a project as the page names it: the last element of its
// root, as the session list does.
func projectName(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Base(root)
}

// spendPage is the Spend table, the By day chart below it and the When grid
// under that, with what the figures are short of: a catch-up not done yet,
// lines too long to read, history this account could not read, a tally that
// could not be read and was counted again, or one that could not be saved.
func spendPage(fig spendFigures, tallyErr error, rows []usage.Row, since time.Time, sinceNote string, detail bool, now time.Time) []view.Section {
	var warnings []view.Error
	if fig.tally == nil {
		fig.tally = usage.New()
		warnings = append(warnings, *view.Errorf(codeUsageTally, "the tokens in the CLIs' history could not be counted: %v", tallyErr))
	} else if errors.Is(tallyErr, usage.ErrUnreadable) {
		warnings = append(warnings, *view.Errorf(codeUsageTally,
			"the token totals rta keeps could not be read, and were counted again from the history still on this machine; the one that could not be read is kept as usage.json.unreadable: %v", tallyErr))
	} else if tallyErr != nil {
		warnings = append(warnings, *view.Errorf(codeUsageTally,
			"what was read of the history could not be saved, and is read again next time: %v", tallyErr))
	}
	if sinceNote != "" {
		warnings = append(warnings, view.Error{Code: codeUsageSince, Advisory: true, Message: sinceNote})
	}
	switch p := fig.progress; {
	case p.Busy:
		warnings = append(warnings, view.Error{Code: codeUsageCounting, Advisory: true,
			Message: p.Note() + ": the figures are what it last saved"})
	case !p.Done():
		warnings = append(warnings, view.Error{Code: codeUsageCounting, Advisory: true,
			Message: p.Note() + ": the figures are what is read so far"})
	}
	if n := fig.progress.Long; n > 0 {
		warnings = append(warnings, view.Error{Code: codeUsageLong, Advisory: true,
			Message: fmt.Sprintf("%s of the CLIs' history too long to read %s skipped: what %s spent is not counted",
				amount(float64(n), "line"), plural(n, "was", "were"), plural(n, "its call", "their calls"))})
	}
	// A file that is gone is not one of them: a transcript the CLI pruned was
	// counted while it was there. These are the ones there and not readable,
	// a mode set by hand or a volume that failed, whose calls are missing from
	// every figure with nothing else on the page to say so.
	if n := fig.progress.Unreadable; n > 0 {
		warnings = append(warnings, view.Error{Code: codeUsageHistory, Advisory: true,
			Message: fmt.Sprintf("%d %s of the CLIs' history could not be read: what %s not counted",
				n, plural(n, "file or directory", "files or directories"), plural(n, "it holds is", "they hold is"))})
	}
	sec := spendSection(fig, rows, since, detail, now)
	tbl, _ := sec.View.(view.Table)
	tbl.Warnings = append(warnings, tbl.Warnings...)
	sec.View = tbl
	out := []view.Section{sec}
	zone := timefmt.Zone()
	if day, ok := byDaySection(fig, rows, since, detail, now, zone); ok {
		out = append(out, day)
	}
	if when, ok := whenSection(rows, now, zone); ok {
		out = append(out, when)
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// spendSection is the Spend table: by CLI and model, and under detail by
// project and tier too, with the prices each row was worked out from.
func spendSection(fig spendFigures, rows []usage.Row, since time.Time, detail bool, now time.Time) view.Section {
	group := spendGroup(detail)
	cols := []view.Column{{Name: "CLI"}, {Name: "Model"}}
	if detail {
		cols = append(cols, view.Column{Name: "Project"})
	}
	cols = append(cols,
		view.Column{Name: "Input", Kind: view.KindNumber},
		view.Column{Name: "Cache Write", Kind: view.KindNumber, Priority: 2},
		view.Column{Name: "Cache Read", Kind: view.KindNumber, Priority: 1},
		view.Column{Name: "Output", Kind: view.KindNumber},
		view.Column{Name: "Cost", Kind: view.KindNumber},
	)
	if detail {
		cols = append(cols, view.Column{Name: "Prices", Priority: 3})
	}
	tbl := view.Table{Columns: cols}
	var total float64
	var priced, fromTable, unpriced bool
	warned := map[[2]string]bool{}
	for _, s := range spendRows(rows, fig.prices, group) {
		model := s.Model
		if s.Provider == usage.ProviderOwnKey {
			model += " (own key)"
		}
		if detail && s.Tier != "" {
			model += " (" + s.Tier + ")"
		}
		cells := []view.Cell{view.Plain(labelOf(s.CLI)), view.Plain(model)}
		if detail {
			cells = append(cells, view.Plain(cmp.Or(projectName(s.Project), "—")))
		}
		cells = append(cells,
			tokenCell(s.Input), tokenCell(s.Write5m+s.Write1h), tokenCell(s.Read), tokenCell(s.Output))
		if s.Priced {
			cells = append(cells, view.Number(dollars(s.USD), s.USD))
			total += s.USD
			priced = true
			fromTable = fromTable || strings.HasPrefix(s.Applied.Source, "rta's table")
		} else {
			cells = append(cells, view.Plain("—"))
			unpriced = true
			if w := [2]string{s.Model, s.Provider}; !warned[w] {
				warned[w] = true
				tbl.Warnings = append(tbl.Warnings, noPrice(fig.prices, s.Key))
			}
		}
		if detail {
			cells = append(cells, view.Plain(pricesNote(s)))
		}
		tbl.Add(cells...)
	}
	tbl.Total = len(tbl.Rows)
	if len(tbl.Rows) == 0 {
		tbl.Empty = emptySpend()
		if !since.IsZero() && len(fig.tally.Rows(time.Time{})) > 0 {
			tbl.Empty = "No tokens spent since " + format.ClockAt(since, now) + "."
		}
	}
	title := "Spend"
	if priced {
		title += " — "
		if unpriced {
			title += "at least "
		}
		title += dollars(total) + " at API list price"
		if fromTable {
			title += ", prices as of " + usage.PricesChecked
		}
	}
	return view.Section{ID: "spend", Title: title, View: tbl}
}

// emptySpend is the Spend table with no history at all.
func emptySpend() string {
	read := usage.Histories()
	for i, name := range read {
		if c, ok := aicli.Find(name); ok {
			read[i] = c.ShortLabel()
		}
	}
	said := []string{"No history from " + format.Or(read) + " on this machine."}
	for _, c := range aicli.Clients() {
		if c.NoHistory != "" {
			said = append(said, c.NoHistory)
		}
	}
	return strings.Join(said, " ")
}

func tokenCell(n int64) view.Cell { return view.Number(tokens(n), float64(n)) }

// noPrice is the warning for a model the page could not price, addressed to
// what the person can do about it.
func noPrice(prices usage.Prices, k usage.Key) view.Error {
	w := view.Error{Code: codeUsageNoPrice, Advisory: true}
	switch {
	case prices.Overrides(k.Model):
		w.Message = fmt.Sprintf("your `hooks.prices` entry for %s leaves out a price its calls need: "+
			"every kind of token they hold needs one", k.Model)
	case k.Provider == usage.ProviderOwnKey:
		w.Message = fmt.Sprintf("%s runs on your own key, whose price rta cannot know: "+
			"add it under `hooks.prices` in rta's config file", k.Model)
	default:
		w.Message = fmt.Sprintf("no price for %s: add one under `hooks.prices` in rta's config file", k.Model)
	}
	return w
}

// pricesNote is where a row's cost came from, with the prices per million
// tokens it was worked out at.
func pricesNote(s spendRow) string {
	if !s.Priced {
		return "—"
	}
	r := s.Applied.Rates
	if r == (usage.Rates{}) {
		return s.Applied.Source
	}
	return fmt.Sprintf("%s in · %s write · %s read · %s out per million — %s",
		rate(r.Input), rate(r.Write5m), rate(r.Read), rate(r.Output), s.Applied.Source)
}

func rate(v float64) string {
	return "$" + strconv.FormatFloat(v, 'f', -1, 64)
}

// byDaySection is a line per CLI of what it spent each day, priced calls
// only, from since's day to today's. Nothing priced, or a single day, is no
// chart: a line needs two points to say anything.
func byDaySection(fig spendFigures, rows []usage.Row, since time.Time, detail bool, now time.Time, zone *time.Location) (view.Section, bool) {
	start := since
	if start.IsZero() && len(rows) > 0 {
		start = rows[0].Hour
	}
	day := func(t time.Time) time.Time {
		y, m, d := t.In(zone).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, zone)
	}
	var days []time.Time
	for d := day(start); !d.After(day(now)); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	if len(days) < 2 {
		return view.Section{}, false
	}
	index := make(map[time.Time]int, len(days))
	for i, d := range days {
		index[d] = i
	}
	// A group the table shows "—" for is out of its total, and out of the
	// lines too: a chart that summed above "at least $X" beside it would
	// say two things.
	group := spendGroup(detail)
	unpriced, without := map[usage.Key]bool{}, map[string]bool{}
	for _, s := range spendRows(rows, fig.prices, group) {
		if !s.Priced {
			unpriced[s.Key], without[s.Model] = true, true
		}
	}
	spent := map[string][]float64{}
	for _, r := range rows {
		if !holdsSpend(r.Counts) || unpriced[group(r.Key)] {
			continue
		}
		i, ok := index[day(r.Hour)]
		if !ok {
			continue
		}
		usd, _, priced := fig.prices.Cost(r.Key, r.Hour, r.Counts)
		if !priced || usd <= 0 {
			continue
		}
		if spent[r.CLI] == nil {
			spent[r.CLI] = make([]float64, len(days))
		}
		spent[r.CLI][i] += usd
	}
	if len(spent) == 0 {
		return view.Section{}, false
	}
	var order []string
	for _, c := range hook.CLIs() {
		order = append(order, c.Name)
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for name := range spent {
			if !yield(name) {
				return
			}
		}
	})
	inorder.By(names, func(a, b string) int {
		ia, ib := slices.Index(order, a), slices.Index(order, b)
		if ia < 0 {
			ia = len(order)
		}
		if ib < 0 {
			ib = len(order)
		}
		return cmp.Compare(ia, ib)
	})
	// Every series has a point for each day, a day with no spend a zero, so
	// one name a day names the same position in all of them.
	chart := view.Chart{Kind: view.ChartLine, Unit: "$"}
	for _, d := range days {
		chart.Labels = append(chart.Labels, d.Format("Jan 2"))
	}
	for _, name := range names {
		chart.Series = append(chart.Series, view.Series{Name: labelOf(name), Points: spent[name]})
	}
	title := fmt.Sprintf("By day — %s to %s", chart.Labels[0], chart.Labels[len(chart.Labels)-1])
	// Said over the lines, since a day spent on a model with no price is drawn
	// as a day nothing was spent on.
	switch len(without) {
	case 0:
	case 1:
		for model := range without {
			title += ", without " + cmp.Or(model, "a model") + ", which has no price"
		}
	default:
		title += ", without " + format.CountOf(len(without), "model") + " that have no price"
	}
	return view.Section{ID: "byday", Title: title, View: chart}, true
}

// whenSection is when the work happened: a grid of the model calls made, a row
// for each weekday, Monday first, and a column for each hour of the day, in the
// zone the page cuts its days in. Every call in the window counts, whatever CLI
// made it and whether or not a price is known for it, since the grid says when
// and not what it cost. With no call there is no grid.
//
// It counts calls and not tokens: cache reads are so much larger than anything
// else a call holds that a grid of tokens would be drawn by what was read back,
// and a call is the same thing in every CLI, which tokens are not, so the CLIs
// add up in one cell.
//
// The tally keeps hours of UTC. In a zone that is not a whole number of hours
// from it, half of each hour of the zone is in one of the tally's and half in
// the next, and a bucket is counted in the hour of the zone it starts in, as
// By day's lines start on the half hour nearest a midnight.
//
// It points at the hour it is now, which is what a person reads the grid
// against: whether this is an hour they work, and what the next ones hold.
func whenSection(rows []usage.Row, now time.Time, zone *time.Location) (view.Section, bool) {
	var grid [7][24]float64
	var total int64
	weekday := func(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }
	for _, r := range rows {
		if r.Calls <= 0 {
			continue
		}
		at := r.Hour.In(zone)
		grid[weekday(at)][at.Hour()] += float64(r.Calls)
		total += r.Calls
	}
	if total == 0 {
		return view.Section{}, false
	}
	here := now.In(zone)
	chart := view.Chart{Kind: view.ChartHeat, Unit: "calls",
		Mark: &view.Mark{Series: weekday(here), Point: here.Hour(), Label: "now"}}
	for hour := range 24 {
		chart.Labels = append(chart.Labels, strconv.Itoa(hour))
	}
	for day, cells := range grid {
		name := time.Weekday((day + 1) % 7).String()[:3]
		chart.Series = append(chart.Series, view.Series{Name: name, Points: cells[:]})
	}
	return view.Section{ID: "when", Title: "When — model calls by weekday and hour", View: chart}, true
}

// creditsRow is the month of c, a CLI whose plan a person states, as the plans
// section shows it: the credits (or premium requests) this machine's Copilot
// CLI spent since the 1st at 00:00 UTC, when every Copilot allowance resets,
// against the allowance a person stated under hooks.plans.copilot. Copilot
// keeps no figure of the allowance itself, so without one the row says what was
// spent and where to say the rest. Nothing spent and no allowance is no row.
func creditsRow(c hook.CLI, rows []usage.Row, allowance map[string]config.Allowance, now time.Time) (planRow, bool) {
	utc := now.UTC()
	month := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	var credits, premium float64
	for _, r := range rows {
		if r.CLI != c.Name || r.Hour.Before(month) {
			continue
		}
		credits += float64(r.NanoAIU) / 1e9
		premium += r.Premium
	}
	row := planRow{CLI: c.Label, Window: "credits", Resets: month.AddDate(0, 1, 0), State: plans.StateCurrent,
		Source: "this machine's " + c.ShortLabel() + " history"}
	a, stated := allowance[c.Name]
	if !stated {
		switch {
		case credits > 0:
			row.Text = amount(credits, "credit") + " this month"
		case premium > 0:
			row.Window = "premium requests"
			row.Text = amount(premium, "premium request") + " this month"
		default:
			return planRow{}, false
		}
		row.Source += " — set " + allowanceKey(c) + " to see the allowance"
		return row, true
	}
	used := credits
	if a.Unit == config.AllowanceRequests {
		row.Window, used = "premium requests", premium
	}
	share := used / a.N * 100
	row.Used = &share
	return row, true
}

// amount is "1 credit", "12.5 credits", "6,049 credits": a tenth while it
// tells, whole from a hundred.
func amount(n float64, unit string) string {
	n = math.Round(n*10) / 10
	text := strconv.FormatFloat(n, 'f', -1, 64)
	if n >= 100 {
		n = math.Round(n)
		text = thousands(int64(n))
	}
	if n != 1 {
		unit += "s"
	}
	return text + " " + unit
}

// refusalRows is a window row for each limit refusal in the history of the
// CLI configured at root, newer than the figures its status line last saw:
// Claude Code says a limit refused a call only in its transcript, and the
// status line's figure from before it is then out of date. A refusal is shown
// until a day after its window reset.
func refusalRows(refusals []usage.Refusal, snaps []plans.Snapshot, root, label string, now time.Time) []planRow {
	var out []planRow
	for _, r := range refusals {
		if r.Root != root || now.Sub(r.Resets) > refusalShown {
			continue
		}
		newer := slices.ContainsFunc(snaps, func(s plans.Snapshot) bool {
			return s.CLI == r.CLI && s.Root == r.Root && s.At.After(r.At)
		})
		if newer {
			continue
		}
		full := 100.0
		out = append(out, planRow{CLI: label, Window: refusedWindow(r.Window), Used: &full, Resets: r.Resets,
			State: plans.Window{Resets: r.Resets}.StateAt(now), Seen: r.At,
			Source: "history: a limit refused a request at " + format.ClockAt(r.At, now)})
	}
	return out
}

// planCallSince says a call went through on a stated plan, Copilot's, after its
// quota refused one: credits bought since, or an allowance raised, end the refusal
// before the month does. The tally counts by the hour, so only a call in a
// later hour than the refusal's says so.
//
// Claude Code's refusals are not ended this way: extra usage lets calls
// through a window that is still used up, and the window says so until it
// resets or a status line hands over a newer figure.
func planCallSince(t *usage.Tally, r usage.Refusal) bool {
	return slices.ContainsFunc(t.Rows(r.At.Truncate(time.Hour).Add(time.Hour)), func(row usage.Row) bool {
		return row.CLI == r.CLI && row.Provider == usage.ProviderPlan && row.Calls > 0
	})
}

// refusedWindow names a refused window as the status line's figures do, so
// that a refusal stands in the place of the figure it outdates.
func refusedWindow(name string) string {
	switch name {
	case "five_hour":
		return "5h"
	case "seven_day":
		return "week"
	case "quota":
		return "credits"
	}
	return strings.ReplaceAll(name, "_", " ")
}

// mergeRows lays add over rows: a row for a window rows already has takes its
// place, any other goes after its CLI's last row, or where its CLI falls in
// the CLI table, and a CLI with a row has no note saying it has none.
func mergeRows(rows, add []planRow) []planRow {
	for _, a := range add {
		rows = slices.DeleteFunc(rows, func(r planRow) bool { return r.Note != "" && r.CLI == a.CLI })
		if i := slices.IndexFunc(rows, func(r planRow) bool { return r.CLI == a.CLI && r.Window == a.Window }); i >= 0 {
			rows[i] = a
			continue
		}
		at := len(rows)
		if last := lastIndex(rows, func(r planRow) bool { return r.CLI == a.CLI }); last >= 0 {
			at = last + 1
		} else if i := slices.IndexFunc(rows, func(r planRow) bool { return cliOrder(r.CLI) > cliOrder(a.CLI) }); i >= 0 {
			at = i
		}
		rows = slices.Insert(rows, at, a)
	}
	return rows
}

func lastIndex(rows []planRow, f func(planRow) bool) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if f(rows[i]) {
			return i
		}
	}
	return -1
}

// cliOrder is where a CLI, by the name a page gives it, falls in the CLI table.
func cliOrder(name string) int {
	base, _, _ := strings.Cut(name, " (")
	for i, c := range hook.CLIs() {
		if c.Label == base {
			return i
		}
	}
	return len(hook.CLIs())
}

// dollars is a cost as the page prints it: cents under $100, whole dollars
// from there, and "<$0.01" for something that rounds to nothing but is not.
func dollars(v float64) string {
	switch {
	case v == 0:
		return "$0.00"
	case v < 0.005:
		return "<$0.01"
	case math.Round(v*100) < 10000:
		return fmt.Sprintf("$%.2f", v)
	}
	return "$" + thousands(int64(math.Round(v)))
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// tokens is a count of tokens as a glance takes it in: "950", "1.2K", "41K",
// "1.2M". One decimal while the figure is under ten of its unit, none after.
func tokens(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10)
	}
	const units = "KMBT"
	v, unit := float64(n), -1
	for unit < len(units)-1 && v >= 999.5 {
		v /= 1000
		unit++
	}
	text := strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	if v < 9.95 {
		text = strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
	}
	return text + units[unit:unit+1]
}
