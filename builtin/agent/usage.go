// Plan headroom: how much of each AI CLI's plan is used, and when it comes
// back, from the figures the CLIs hand out themselves — Claude Code's and
// Antigravity's to the status line rta can be (internal/hook), Codex's in its
// session history (internal/plans). The overview's `plans` row is the glance;
// agent.usage is the page, with where each figure came from and how old it is.
//
// A figure is the CLI's own, as its plan's server reported it, never one rta
// worked out: rta does not know a plan's allowance, and a guess at one would
// be read as the truth exactly when it matters, near the limit.
package agent

import (
	"cmp"
	"context"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const codeUsageUnreadable = "agent.usage.unreadable"

// figureFresh is how old a figure can be and still pass for the plan's state
// now. A status line in use rewrites its snapshot at least once a minute, so an
// older figure is from a CLI not in use right now, and what was used since is
// not known: the overview's row says when it was seen.
const figureFresh = 15 * time.Minute

func usageCapabilities() []plugin.Capability {
	lined, kept, stated := plansOnLine(), plansInHistory(), plansStated()
	return []plugin.Capability{{
		ID:      "agent.usage",
		Title:   "Plan usage",
		Summary: "How much of each AI CLI's plan is used, and when it comes back",
		Description: "One row per window of each AI CLI's plan — " +
			strings.Join(append(eachOne(lined, windowsOf), eachOne(kept, windowsOf)...), ", ") +
			" — with how much of it is used, " +
			"when it resets, when the figure was seen and where it came from: the status line, for " +
			format.And(eachOne(lined, named)) + ", which hand their plan's figures only to the command that " +
			"draws it (`rta hook install` says how to make rta that command), or the history " +
			format.And(eachOne(kept, named)) + " " + format.Plural(len(kept), "keeps of its", "keep of their") +
			" sessions. A window that has reset since its figure was seen says so, and " +
			"not the old figure; a limit that refused a request since is shown in its place. A CLI on " +
			"this machine without figures says why. The figures are the CLI's own, as its plan's " +
			"server reported them: rta knows no plan's allowance and works none out, except " +
			format.And(eachOne(stated, func(c hook.CLI) string { return c.ShortLabel() + "'s" })) +
			", which a person states under " +
			format.And(eachOne(stated, allowanceKey)) + ". Below the plans, what the calls in the " +
			"CLIs' own histories spent, by CLI and model — tokens, and dollars at API list price from " +
			"rta's dated table or hooks.prices — what that cost went on, by project, who made the calls " +
			"(the session itself or its subagents), how large their prompts were and what kind of token " +
			"they were for, the sessions that cost the most, which enter opens, a line per CLI of its " +
			"dollars by day, and a grid of " +
			"when the model calls were made, by weekday and hour.",
		Safety:     plugin.Read,
		Idempotent: true,
		Live:       true,
		Detailed:   true,
		NoPreview:  true, // agent.overview's plans row is the tile; this is the page
		HumanOnly:  true,
		Inputs: []plugin.Field{
			{Name: "since", Type: plugin.String, Default: "7d", Suggest: suggestSince,
				Help: "the spend since this: `today`, a span like `2h` or `3d`, or a date like 2026-08-30"},
			{Name: "cli", Type: plugin.String, Suggest: suggestCLIs,
				Help: "only this CLI's plan and spend"},
			{Name: "project", Type: plugin.String,
				Help: "only the spend in this project, by the name the session list's Project column shows"},
		},
		// Bare, as the session list's own is: the row is the session.
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "agent.session.show", Source: plugin.ActionRow, Section: costliestSection, Bare: true},
		},
		Run: runUsage,
	}}
}

// planRow is one window of one CLI's plan, or, with a Note, a CLI on this
// machine that has no figures to show and why.
type planRow struct {
	// CLI is how a page names the CLI, with the configuration root its
	// figures came from when that is not the one rta reads for it: two
	// Claude Code accounts keep two plans.
	CLI    string
	Window string
	Used   *float64
	Left   *float64
	// Text is a figure with no share to draw, "250 credits this month".
	Text   string
	Resets time.Time
	State  plans.WindowState
	Seen   time.Time
	Source string
	Note   string
}

// planWindows is every window of every CLI's plan rta has figures for, in the
// order of the CLI table, and a note for each CLI found on env's machine with
// none. The error is the first source that could not be read; the rows are
// what the others gave.
func planWindows(dataDir string, env hook.Env, now time.Time) ([]planRow, error) {
	snaps, err := plans.Load(dataDir)
	var out []planRow
	for _, c := range hook.CLIs() {
		if c.Install == nil {
			continue
		}
		mine := slices.DeleteFunc(slices.Clone(snaps), func(s plans.Snapshot) bool { return s.CLI != c.Name })
		if c.PlanInHistory != nil {
			s, ok, cerr := c.PlanInHistory(c.HomeIn(env))
			if cerr != nil && err == nil {
				err = cerr
			}
			if ok {
				s.Root = c.HomeIn(env)
				mine = append(mine, s)
			}
		}
		// The root rta reads for the CLI first, then the others by path.
		home := c.HomeIn(env)
		inorder.By(mine, func(a, b plans.Snapshot) int {
			if (a.Root == home) != (b.Root == home) {
				if a.Root == home {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Root, b.Root)
		})
		for _, s := range mine {
			name := c.Label
			if s.Root != "" && s.Root != home {
				name += " (" + env.Shown(s.Root) + ")"
			}
			if len(s.Windows) == 0 {
				out = append(out, planRow{CLI: name, Seen: s.At, Source: s.Source, Note: noFigures(c)})
				continue
			}
			for _, w := range s.Windows {
				label := w.Label
				if label == "" {
					label = w.Name
				}
				out = append(out, planRow{CLI: name, Window: label, Used: w.Used, Left: w.Left, Resets: w.Resets,
					State: w.StateAt(now), Seen: s.At, Source: s.Source})
			}
		}
		if len(mine) == 0 && c.Found(env) {
			out = append(out, planRow{CLI: c.Label, Note: c.Plan.NoneYet})
		}
	}
	return out, err
}

// noFigures is why a CLI's status line ran and carried no plan.
func noFigures(c hook.CLI) string {
	if c.Plan.NoneSent != "" {
		return c.Plan.NoneSent
	}
	return c.Label + " sent no plan figures"
}

// emptyPlans is the page when no CLI has handed rta a plan's figures.
func emptyPlans() string {
	kept := plansInHistory()
	return "No AI CLI has handed rta its plan's figures yet. " + format.And(eachOne(plansOnLine(), named)) + " hand theirs " +
		"to their status line, which `rta hook install` says how to make rta's; " +
		format.And(eachOne(kept, owning)) + " are read from " +
		format.Plural(len(kept), "its history", "their histories") + "."
}

// plansOnLine are the CLIs that hand their plan's figures to their status line,
// plansInHistory those whose own history has them, and plansStated those whose
// plan a person states: three ways a figure gets here, in the order of the CLI
// table.
func plansOnLine() []hook.CLI {
	return cliWhere(func(c hook.CLI) bool { return c.ReadLine != nil })
}

func plansInHistory() []hook.CLI {
	return cliWhere(func(c hook.CLI) bool { return c.PlanInHistory != nil })
}

func plansStated() []hook.CLI { return cliWhere(planStated) }

func planStated(c hook.CLI) bool { return c.Plan != nil && c.Plan.Stated }

func cliWhere(has func(hook.CLI) bool) []hook.CLI {
	return slices.DeleteFunc(hook.CLIs(), func(c hook.CLI) bool { return !has(c) })
}

// eachOne is what say has to say of each of clis, for a sentence that lists
// them.
func eachOne(clis []hook.CLI, say func(hook.CLI) string) []string {
	out := make([]string, len(clis))
	for i, c := range clis {
		out[i] = say(c)
	}
	return out
}

func named(c hook.CLI) string { return c.Label }

func owning(c hook.CLI) string { return c.Label + "'s" }

func windowsOf(c hook.CLI) string { return owning(c) + " " + c.Plan.Windows }

// allowanceKey is where a person states c's plan in the configuration.
func allowanceKey(c hook.CLI) string { return "hooks.plans." + c.Name }

func runUsage(_ context.Context, req plugin.Request) (view.View, error) {
	now := time.Now()
	since, sinceNote, sinceErr := parseSince(req.String("since"), codeUsageSince)
	if sinceErr != nil {
		return nil, sinceErr.WithInput("since")
	}
	only, cliErr := cliFilter(req.String("cli"))
	if cliErr != nil {
		cliErr.Code = codeUsageCLI
		return nil, cliErr.WithInput("cli")
	}
	filter := spendFilter{cli: only.Name, project: strings.TrimSpace(req.String("project"))}
	env := hook.HostEnv()
	rows, err := planWindows(paths.Data(), env, now)

	fig, tallyErr := tallyFor(req, now, pageBudget)
	var spent []usage.Row
	if fig.tally != nil {
		// The month's rows too when the window starts later: Copilot's
		// credits are counted from the 1st whatever the page's since.
		utc := now.UTC()
		from := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
		if since.Before(from) {
			from = since
		}
		all := fig.tally.Rows(from)
		// A plan is the account's, not a project's: the credits are counted
		// before --project narrows the rows, or one project's share would
		// read as the room left.
		rows = withTallyRows(rows, fig, all, only.Name, env, now)
		spent = slices.DeleteFunc(all, func(r usage.Row) bool {
			return !filter.keeps(r.Key) || !spentSince(r, since)
		})
	}
	if only.Name != "" {
		rows = slices.DeleteFunc(rows, func(r planRow) bool { return cliOrder(r.CLI) != cliOrder(only.Label) })
	}
	tbl := view.Table{
		Columns: []view.Column{
			{Name: "CLI"},
			{Name: "Window"},
			{Name: "Used", Kind: view.KindUsage},
			{Name: "Resets", Kind: view.KindTimestamp},
			{Name: "Seen", Kind: view.KindTimestamp, Priority: 1},
			{Name: "From", Priority: 2},
		},
		Empty: emptyPlans(),
	}
	var without view.KeyValue
	for _, r := range rows {
		if r.Note != "" {
			without.Pairs = append(without.Pairs, view.Pair{Key: r.CLI, Value: r.Note})
			continue
		}
		used, resets, seen := view.Plain("—"), view.Plain("—"), view.Plain("—")
		switch {
		case r.State == plans.StateResetSince:
			resets = view.Time("reset since "+format.ClockAt(r.Resets, now), r.Resets)
		case r.Used != nil:
			used = view.Number(percent(*r.Used), *r.Used)
		case r.Left != nil:
			used = view.Plain(left(*r.Left))
		case r.Text != "":
			used = view.Plain(r.Text)
		}
		if r.State == plans.StateCurrent && !r.Resets.IsZero() {
			resets = view.Time(plans.Clock(r.Resets, now), r.Resets)
		}
		if !r.Seen.IsZero() {
			seen = view.Ago(r.Seen)
		}
		tbl.Add(view.Plain(r.CLI), view.Plain(r.Window), used, resets, seen, view.Plain(r.Source))
	}
	tbl.Total = len(tbl.Rows)
	if err != nil {
		tbl.Warnings = append(tbl.Warnings, *view.Errorf(codeUsageUnreadable, "a plan's figures could not be read: %v", err))
	}
	page := view.Sections{Items: []view.Section{{ID: "plans", Title: "Plans", View: tbl}}}
	page.Items = append(page.Items, spendPage(fig, tallyErr, spent, since, sinceNote, req.Bool("detail"), now)...)
	if len(without.Pairs) > 0 {
		page.Items = append(page.Items, view.Section{ID: "without", Title: "Without figures", View: without})
	}
	return page, nil
}

// withTallyRows lays over rows what only the tally knows of a plan: Copilot's
// credits this month, from spent, and the limits that refused a request since
// a status line's last figures. only is the one CLI whose rows are wanted, ""
// for all of them.
func withTallyRows(rows []planRow, fig spendFigures, spent []usage.Row, only string, env hook.Env, now time.Time) []planRow {
	snaps, _ := plans.Load(paths.Data()) // planWindows said if they could not be read
	for _, c := range hook.CLIs() {
		if only != "" && c.Name != only {
			continue
		}
		if planStated(c) {
			if credits, ok := creditsRow(c, spent, fig.allowance, now); ok {
				rows = mergeRows(rows, []planRow{credits})
			}
		}
		refused := slices.DeleteFunc(slices.Clone(fig.tally.Refusals), func(r usage.Refusal) bool {
			return r.CLI != c.Name || planStated(c) && planCallSince(fig.tally, r)
		})
		rows = mergeRows(rows, refusalRows(refused, snaps, c.HomeIn(env), c.Label, now))
	}
	return rows
}

// plansRow is the overview's row on the AI CLIs' plans: each CLI's window
// nearest its limit, and on the page every window; a warning at the band
// every usage bar in rta warns at, and a failure once a window is used up.
// A window that reset since its figure was seen counts for nothing: what is
// used of it now is not known, and it is at most what was used since. With
// no figure at all there is no row, which says nothing that is not so.
//
// The number is the most used of the windows that still hold, for a tile's
// trend.
//
// fig is the tally the overview caught up once for this row and the cost's:
// the windows only it knows (Copilot's credits, a limit that refused a
// request) are the page's Plans too, and a glance that left them out would
// say all is well with the allowance spent. A count with no allowance to read
// it against is not headroom, and stays on the page.
//
// On a tile the plan nearest its limit leads the row once the row warns of it
// (planOnATile): a line there is cut from its end, and what was left of it could be
// a plan with room under the colour of one without.
func plansRow(tile, detail bool, now time.Time, fig spendFigures, found *view.Verdict) (activityRow, float64, bool, bool) {
	// The notes on CLIs without figures are the page's, so whether a CLI is on
	// PATH changes nothing here, and a tile refreshed every few seconds need
	// not look.
	env := hook.HostEnv()
	env.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	rows, err := planWindows(paths.Data(), env, now)
	if fig.tally != nil {
		utc := now.UTC()
		month := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
		rows = withTallyRows(rows, fig, fig.tally.Rows(month), "", env, now)
		rows = slices.DeleteFunc(rows, func(r planRow) bool { return r.Used == nil && r.Left == nil && r.Text != "" })
	}
	var groups [][]planRow
	for _, r := range rows {
		if r.Note != "" {
			continue
		}
		if n := len(groups); n > 0 && groups[n-1][0].CLI == r.CLI {
			groups[n-1] = append(groups[n-1], r)
			continue
		}
		groups = append(groups, []planRow{r})
	}
	if len(groups) == 0 {
		if err != nil {
			found.Warn("plans could not be read")
			return activityRow{Pair: view.Pair{Key: "plans", Value: view.CouldNotRead(err.Error())}}, 0, false, true
		}
		return activityRow{}, 0, false, false
	}
	if tile {
		inorder.By(groups, func(a, b []planRow) int {
			return cmp.Compare(nearLimit(nearest(b)), nearLimit(nearest(a)))
		})
	}
	var parts []string
	worst, worstOK := planRow{}, false
	for _, g := range groups {
		name := g[0].CLI
		part := name + " " + windowLine(nearest(g), false, now)
		switch {
		case tile:
			part = planOnATile(shortName(name), nearest(g), now)
		case detail:
			var ws []string
			for _, r := range g {
				ws = append(ws, windowLine(r, false, now))
			}
			part = name + " " + strings.Join(ws, " · ")
		}
		if seen := g[0].Seen; !tile && !seen.IsZero() && now.Sub(seen) > figureFresh {
			part += ", as of " + format.ClockAt(seen, now)
		}
		parts = append(parts, part)
		for _, r := range g {
			if r.State == plans.StateCurrent && r.Used != nil && (!worstOK || *r.Used > *worst.Used) {
				worst, worstOK = r, true
			}
		}
	}
	sep := " · "
	if detail && !tile {
		sep = " — "
	}
	value := strings.Join(parts, sep)
	// Graded as printed: 79.6 reads "80%" and 99.6 reads "100%", and a verdict
	// that disagrees with the figure beside it is the one a reader stops trusting.
	printed := 0.0
	if worstOK {
		printed = math.Round(*worst.Used)
	}
	switch {
	case worstOK && printed >= 100:
		value = "fail — " + value
		if tile {
			found.Fail("plan used up")
		} else {
			found.Fail(worst.CLI + "'s " + worst.Window + " window is used up")
		}
	case worstOK && printed >= view.UsageWarn:
		value = "warn — " + value
		if tile {
			found.Warn("plan at " + percent(*worst.Used))
		} else {
			found.Warn(worst.CLI + "'s " + worst.Window + " window is " + percent(*worst.Used) + " used")
		}
	}
	row := activityRow{Pair: view.Pair{Key: "plans", Value: value}}
	if !worstOK {
		return row, 0, false, true
	}
	row.Figure = "plan_used"
	return row, *worst.Used, true, true
}

// nearest is the window of one CLI's plan nearest its limit: the most used of
// those that still hold, else one that still holds, else the first.
func nearest(g []planRow) planRow {
	best, ok := g[0], false
	for _, r := range g {
		if r.State != plans.StateCurrent {
			continue
		}
		switch {
		case !ok:
			best, ok = r, true
		case r.Used != nil && (best.Used == nil || *r.Used > *best.Used):
			best = r
		}
	}
	return best
}

// nearLimit is how much of r's window is used, as it is printed, where that is
// enough to warn of, and 0 where it is not or is not known now.
func nearLimit(r planRow) float64 {
	if r.State != plans.StateCurrent || r.Used == nil {
		return 0
	}
	if printed := math.Round(*r.Used); printed >= view.UsageWarn {
		return printed
	}
	return 0
}

// planOnATile is the plan called name on a tile, r being its window nearest the
// limit: "Claude Code 62%", and once that is near, "92% Claude Code, back 15:51".
// How much and until when are what somebody waits by, and the line is cut from its
// end: after the name, a tile a third of a screen wide had no cell for the figure
// it warned of.
func planOnATile(name string, r planRow, now time.Time) string {
	if nearLimit(r) == 0 {
		return name + " " + windowLine(r, true, now)
	}
	line := percent(*r.Used) + " " + name
	if !r.Resets.IsZero() {
		line += ", back " + plans.Clock(r.Resets, now)
	}
	return line
}

// windowLine is one window as the overview says it: "5h 62%, back 15:51", or
// "5h reset since 09:00"; on a tile the share alone.
func windowLine(r planRow, tile bool, now time.Time) string {
	if r.State == plans.StateResetSince {
		if tile {
			return r.Window + " reset"
		}
		return r.Window + " reset since " + format.ClockAt(r.Resets, now)
	}
	share := ""
	switch {
	case r.Used != nil:
		share = percent(*r.Used)
	case r.Left != nil:
		share = left(*r.Left)
	}
	if tile {
		return share
	}
	line := r.Window + " " + share
	if !r.Resets.IsZero() {
		line += ", back " + plans.Clock(r.Resets, now)
	}
	return line
}

// shortName is a CLI's name as a tile has room for: Copilot CLI's short
// label, and no configuration root.
func shortName(name string) string {
	base, _, _ := strings.Cut(name, " (")
	for _, c := range hook.CLIs() {
		if c.Label == base {
			return c.ShortLabel()
		}
	}
	return base
}

func percent(v float64) string {
	return strconv.Itoa(int(math.Round(v))) + "%"
}

func left(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64) + " left"
}
