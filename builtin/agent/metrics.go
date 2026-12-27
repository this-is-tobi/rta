package agent

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The record, as numbers a dashboard already knows how to draw.
//
// The Grafana stack answers this in two halves and rta has to meet both.
// **Loki takes the lines** — `agent log --after <seq> -o json` is already a
// cursor over an append-only record, which is exactly what a log shipper
// wants, and needs nothing here. **Prometheus takes the counters**, and that
// is what this is: one command, the standard text exposition format, written
// into node_exporter's textfile collector by a timer. No listener, no port,
// no scrape endpoint in a process that can read your secret store.
//
// Everything below is derived rather than kept. rta stores no counters — the
// ledger is the only state — so a number here is a number somebody could
// recompute from the record, which is the property that makes a security
// metric worth alerting on.
//
// **The last five families, the rta_cli_ ones, are the exception to "from
// the record", and they are not the record's kind of number.** They count
// what the AI CLIs spent and how much of their plans is used, and those
// figures are not in the sealed record: the hooks see a turn start and end
// but never what a model call cost, so they are read from the CLIs' own
// history files through the token tally (internal/usage). Nothing there is
// sealed — a person can delete a transcript, and the CLIs prune their own —
// so an alert on one is an alert on what this machine's CLIs wrote, and the
// HELP of each says so. What they keep of the rule is the part that makes it
// worth keeping: each is derived and recomputable, from files that are still
// there or from the totals rta kept of them, and a scrape keeps nothing of
// its own beyond what the usage page keeps when it is opened (the tally).
// `mcp serve --observe` exposes them only where those files exist: a pod has
// no CLI history, so there these families are declared and empty, and nothing
// is read from a home that holds nothing.

// runMetrics renders the exposition format.
//
// The cost is one pass, which counts and verifies, over the retained record
// rather than a window: a counter computed from the last N entries is not a
// counter. Retention bounds that at eight segments of eight megabytes, which
// is what a scrape of `mcp serve --observe` pays on a record that is full.
func runMetrics(artifact func(string) (string, bool)) plugin.Handler {
	return func(context.Context, plugin.Request) (view.View, error) {
		body, err := Exposition(artifact)
		if err != nil {
			return nil, err
		}
		return view.Text{Body: body}, nil
	}
}

// Exposition renders the same text runMetrics prints, for a caller that needs
// the bytes rather than a view.
//
// **The comment above says "no listener, no port, no scrape endpoint in a
// process that can read your secret store", and that argument has not been
// abandoned — it has been given the one place it does not reach.** In a pod
// there is no node_exporter and no textfile collector to write into, so the
// recipe above is not a smaller version of scraping; it is nothing at all.
// `rta mcp serve --observe` answers that, and it answers it on a *second*
// listener that the MCP port never becomes: bound separately so an operator
// can keep it off the Service entirely, and with /metrics behind the same
// bearer wall as MCP, because these counters are a map of which agent called
// what and how often it was refused. The original sentence was about not
// putting a scrape endpoint on the port that speaks to agents. It still is not
// there.
//
// artifact is the registry's lookup of the plugin answering for a namespace
// now (registry.Artifact), which a grant's Digest is judged against — see
// grantSamples.
func Exposition(artifact func(string) (string, bool)) (string, error) {
	counts := map[callKey]int{}
	count := func(c agentlog.Call) {
		counts[callKey{c.Cap, c.Agent, string(c.Outcome), string(c.Auth)}]++
	}
	rep, recorded, verifyErr := agentlog.VerifyCalls(count)
	if verifyErr != nil {
		// No verdict, and what was counted on the way to none is part of the
		// record at best. The lines may still be there to count without one: a
		// record whose key is gone, or whose lock another process holds.
		clear(counts)
		var err error
		if recorded, err = agentlog.Calls(count); err != nil {
			return "", view.Errorf("agent.metrics.unreadable", "%v", err)
		}
	}

	var b strings.Builder
	// **Total is Retired + Entries, and that is the whole reason it is a
	// counter.** Counting the retained record alone would fall every time
	// retention drops a segment; Prometheus reads a fall as a process restart
	// and the graph loses the gap. The ledger already tracks what it retired,
	// so the true total survives rotation.
	total := callsEver(rep)
	if verifyErr != nil {
		// No verdict on the record means no retired count either, so the best
		// available answer is what is in front of us — an undercount, and one
		// that only happens when the record is already broken.
		total = float64(recorded)
	}
	metric(&b, "rta_agent_calls_total", "counter",
		"Calls that arrived over MCP, including any the record has since retired.",
		[]sample{{value: total}})
	metric(&b, "rta_agent_calls_retired_total", "counter",
		"Calls dropped by the record's own retention, so the gap below is visible.",
		[]sample{{value: float64(rep.Retired)}})

	// Per-label counts are over the retained record and will step down when
	// retention drops a segment. Prometheus reads that as a counter reset and
	// keeps rate() honest across it, which is the standard behaviour and the
	// reason these are counters rather than gauges.
	metric(&b, "rta_agent_calls_recorded_total", "counter",
		"Calls still in the record, by capability, agent, outcome and how it was authorized.",
		callSamples(counts))

	waiting, pendingErr := consent.Pending()
	metric(&b, "rta_agent_pending", "gauge",
		"Calls parked right now, waiting for a person to approve or deny them.",
		[]sample{{value: float64(len(waiting))}})
	// The companion gauge rta_record_intact already sets the pattern: a
	// count on its own cannot say whether it is trustworthy, so the reader's
	// own confidence is published beside it. Without this, a consent queue
	// rta could not read published rta_agent_pending 0 — indistinguishable
	// from a queue that is genuinely empty — and an alert tuned to catch a
	// parked call sitting too long would never fire on the one failure mode
	// where it cannot see the queue at all.
	pendingReadable := 1.0
	if pendingErr != nil {
		pendingReadable = 0
	}
	metric(&b, "rta_agent_pending_readable", "gauge",
		"1 when the consent queue was read successfully, 0 when rta_agent_pending is stale because it could not be.",
		[]sample{{value: pendingReadable}})

	metric(&b, "rta_grants_active", "gauge",
		"Grants in force right now, by capability and agent.", grantSamples(artifact))

	// The one worth alerting on. A record that stops verifying is either a
	// bug or somebody editing it, and both are things to find out about
	// within minutes rather than at the next review.
	intact := 1.0
	if verifyErr != nil || rep.Broken != 0 {
		intact = 0
	}
	metric(&b, "rta_record_intact", "gauge",
		"1 when the record's hash chain verifies end to end, 0 when it does not.",
		[]sample{{value: intact}})
	metric(&b, "rta_record_bytes", "gauge",
		"Size of the record on disk, across every segment.",
		[]sample{{value: float64(rep.Size)}})
	metric(&b, "rta_record_segments", "gauge",
		"How many files the record is spread over.",
		[]sample{{value: float64(rep.Files)}})

	cliMetrics(&b, time.Now())

	return b.String(), nil
}

// A scrape reads the CLIs' history under a budget of its own, not the page's.
//
// The usage page waits up to 20 seconds the first time it counts a year of
// transcripts, because a person opened it and is looking at it; the TUI reads
// for a second at a time because it redraws every few seconds. A scrape is
// neither: Prometheus gives it a scrape_timeout of ten seconds by default, in
// which the record is counted and verified before this runs, and a scrape
// that times out is a gap in every family, the record's included. Three
// seconds leaves that room, and a first reading that does not finish in it is
// not lost: files are read newest first and the cursor of each is kept, so
// the next scrape carries on, and the counters rise as the history is counted
// (a counter that is still being counted is what a counter that has not seen
// a month yet looks like).
//
// A complete catch-up stands for the next ones in this process for half a
// minute, which is longer than the shortest interval anybody scrapes at, so
// that a scrape every 15 seconds lists the history's files every other time
// and not each time. What the CLIs spent in those 30 seconds is in the
// totals at the scrape after.
const (
	scrapeBudget = 3 * time.Second
	scrapeEvery  = 30 * time.Second
)

// cliMetrics writes the rta_cli_ families: what the AI CLIs spent, and how
// much of their plans is used.
//
// **A catch-up that fails leaves the families empty and never fails the
// scrape.** The record's families are the ones an alert exists for; a home
// rta cannot list, or a tally it cannot lock (a read-only data directory in
// a pod), is a reason for these to be empty and for the usage page to say
// why, and it is no reason for the file to be refused.
func cliMetrics(b *strings.Builder, now time.Time) {
	fig, _ := catchUp(now, scrapeBudget, scrapeEvery)

	// Whether a CLI is on PATH changes nothing here: a CLI with no figures
	// is a note, and notes are the page's.
	env := hook.HostEnv()
	env.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	planned, _ := planWindows(paths.Data(), env, now)
	var spent []usage.Row
	if fig.tally != nil {
		planned = withTallyRows(planned, fig, fig.tally.Rows(time.Time{}), "", env, now)
		spent = countedRows(fig.tally)
	}
	used, resets, observed := planSamples(planned)

	metric(b, "rta_cli_tokens_total", "counter",
		"Tokens the AI CLIs spent, by CLI, model, provider and kind of token (reasoning is a part of output), "+
			"as the CLIs' own history files recorded it on this machine, not sealed.",
		tokenSamples(spent))
	metric(b, "rta_cli_cost_dollars_total", "counter",
		"What the tokens above cost at API list price, rta's dated table or hooks.prices, for the calls that have a price, "+
			"as the CLIs' own history files recorded it on this machine, not sealed. An estimate, not a bill.",
		costSamples(spent, fig.prices))
	metric(b, "rta_cli_plan_used_ratio", "gauge",
		"Share of an AI CLI's plan window used, 0 to 1, as the CLIs' own history files recorded it on this machine, "+
			"not sealed ("+format.And(eachOne(plansOnLine(), owning))+
			" reach rta through its status line). "+
			"Absent for a window that has reset since its figure was seen.",
		used)
	metric(b, "rta_cli_plan_resets_timestamp_seconds", "gauge",
		"When an AI CLI's plan window resets, in Unix seconds, as the CLIs' own history files recorded it on this machine, not sealed.",
		resets)
	metric(b, "rta_cli_plan_observed_timestamp_seconds", "gauge",
		"When rta last saw the figure of an AI CLI's plan window, in Unix seconds, "+
			"as the CLIs' own history files recorded it on this machine, not sealed.",
		observed)
}

// countedRows is every row the counters sum: the hours the tally holds and
// the days it let go of (Gone), so that a sum never falls for the tally's
// keeping less.
func countedRows(t *usage.Tally) []usage.Row {
	return append(t.Gone(), t.Rows(time.Time{})...)
}

// tokenSamples is the tokens every CLI, model and provider spent, a series
// for each kind of token.
//
// **Project, tier and session are summed away.** They are what the usage page
// splits by, and as labels they would make a series for every working
// directory and every session id: the cardinality a metrics store charges
// for, and none a dashboard of what a person spent asks for. All five kinds
// are written for each key that holds a token, zeros included, so that a kind
// first used later is a series that rose from zero and not one that appeared
// already counted, which a rate() would not see.
//
// Rows that hold no tokens (Copilot's credit rows, which carry credits and
// no model) are the plans' and make no series.
//
// **The sums are over every day the tally ever counted (countedRows), not
// only the hours it keeps.** It lets the hours older than hooks.usage_keep
// go, and a sum of what is left would fall each hour it does, which
// Prometheus reads as a restart and a rate() as the whole sum spent again;
// the days it let go of are kept as a total a day for these sums. A sum can
// still fall, rarely: a history file written again from the start, or found
// at its path on another device or inode (a home restored from a backup or
// moved to another disk), has its hours dropped and read again, and until
// that reading is done the sum is lower, which is the counter reset it looks
// like.
func tokenSamples(rows []usage.Row) []sample {
	type key struct{ cli, model, provider string }
	sums := map[key]usage.Counts{}
	for _, r := range rows {
		if r.Tokens() == 0 {
			continue
		}
		k := key{r.CLI, r.Model, r.Provider}
		sum := sums[k]
		sum.Add(r.Counts)
		sums[k] = sum
	}
	keys := slices.Collect(maps.Keys(sums))
	inorder.By(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.cli, b.cli), cmp.Compare(a.model, b.model), cmp.Compare(a.provider, b.provider))
	})
	var out []sample
	for _, k := range keys {
		c := sums[k]
		for _, kind := range []struct {
			name string
			n    int64
		}{
			{"input", c.Input}, {"cache_write_5m", c.Write5m}, {"cache_write_1h", c.Write1h},
			{"cache_read", c.Read}, {"output", c.Output},
		} {
			out = append(out, sample{
				labels: []label{{"cli", k.cli}, {"model", k.model}, {"provider", k.provider}, {"kind", kind.name}},
				value:  float64(kind.n),
			})
		}
	}
	return out
}

// costSamples is what the calls that have a price cost, by CLI and model,
// priced row by row as the usage page prices them: a call's price depends on
// its hour, its tier and whether it went on the person's own key, none of
// which is a label here.
//
// A call with no price (a model not in the table, an own-key call with no
// hooks.prices entry) is left out of the dollars and stays in the tokens:
// counting it as free would read as a saving, and the page says the same.
// The figure is as rta's table and hooks.prices make it now, so a table that
// moves, or a price a person adds, moves the whole history's sum with it, and
// Prometheus reads the step as the counter reset it is.
//
// A sum is rounded to the micro-dollar: thousands of hourly products added
// as floats end in digits no price has (0.1 written as 0.09999999999999999),
// and the step is far below the smallest rate in the table. Rounding never
// makes a larger sum smaller, so the counter stays a counter.
func costSamples(rows []usage.Row, prices usage.Prices) []sample {
	type key struct{ cli, model string }
	sums := map[key]float64{}
	for _, r := range rows {
		if !holdsSpend(r.Counts) {
			continue
		}
		if usd, _, priced := prices.Cost(r.Key, r.Hour, r.Counts); priced {
			sums[key{r.CLI, r.Model}] += usd
		}
	}
	keys := slices.Collect(maps.Keys(sums))
	inorder.By(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.cli, b.cli), cmp.Compare(a.model, b.model))
	})
	out := make([]sample, 0, len(keys))
	for _, k := range keys {
		out = append(out, sample{labels: []label{{"cli", k.cli}, {"model", k.model}}, value: math.Round(sums[k]*1e6) / 1e6})
	}
	return out
}

// planSamples is the three gauges of each plan window the usage page lists.
//
// A window is one series by CLI and window. Two Claude Code accounts keep
// two plans, and two series by one name in a file make it unparseable, so
// the account rta reads for the CLI, which planWindows lists first, is the
// one that is shown.
//
// **The used share is left out of a window that has reset since its figure
// was seen.** What is used of it now is not known, and an alert on 0.95
// would go on firing on a figure from before the reset until the CLI is next
// used. When it resets and when it was seen stand either way, so that a
// dashboard can say how old a figure is. A window with no share to draw
// ("12 left", Copilot's credits with no allowance stated) has no used
// share and the two timestamps it has. Copilot's can pass 1: credits used
// beyond the allowance a person stated.
func planSamples(rows []planRow) (used, resets, observed []sample) {
	shown := map[[2]string]bool{}
	for _, r := range rows {
		if r.Note != "" {
			continue
		}
		labels := []label{{"cli", cliKey(r.CLI)}, {"window", r.Window}}
		id := [2]string{labels[0].value, r.Window}
		if shown[id] {
			continue
		}
		shown[id] = true
		if r.Used != nil && r.State == plans.StateCurrent {
			used = append(used, sample{labels: labels, value: *r.Used / 100})
		}
		if !r.Resets.IsZero() {
			resets = append(resets, sample{labels: labels, value: float64(r.Resets.Unix())})
		}
		if !r.Seen.IsZero() {
			observed = append(observed, sample{labels: labels, value: float64(r.Seen.Unix())})
		}
	}
	return used, resets, observed
}

// cliKey is a CLI as the tally and the record name it ("claude"), from the
// name a plan row shows ("Claude Code (~/.claude-work)").
func cliKey(shown string) string {
	base, _, _ := strings.Cut(shown, " (")
	for _, c := range hook.CLIs() {
		if c.Label == base {
			return c.Name
		}
	}
	return base
}

// sample is one series: its labels and its value.
type sample struct {
	labels []label
	value  float64
}

type label struct{ name, value string }

// metric writes one metric family — HELP, TYPE, then its series, in the order
// the exposition format requires them.
//
// A family with no series still writes its HELP and TYPE. An empty result is
// a fact ("no grants are active"), and a dashboard panel that goes blank
// because a series vanished looks identical to one that broke.
func metric(b *strings.Builder, name, kind, help string, samples []sample) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	for _, s := range samples {
		b.WriteString(name)
		if len(s.labels) > 0 {
			parts := make([]string, 0, len(s.labels))
			for _, l := range s.labels {
				parts = append(parts, l.name+`="`+escapeLabel(l.value)+`"`)
			}
			b.WriteString("{" + strings.Join(parts, ",") + "}")
		}
		fmt.Fprintf(b, " %g\n", s.value)
	}
}

// escapeLabel applies the exposition format's own escaping.
//
// Necessary and not decorative: an agent name is a word the operator typed,
// a capability id comes from a plugin, and either could carry a quote or a
// backslash. One unescaped quote does not corrupt one series, it makes the
// whole file unparseable and the dashboard goes blank.
func escapeLabel(v string) string { return labelEscapes.Replace(v) }

var labelEscapes = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n")

type callKey struct{ cap, agent, outcome, auth string }

// callSamples counts the retained record by the four labels worth splitting
// on, in a stable order so two runs a second apart produce the same file.
func callSamples(counts map[callKey]int) []sample {
	keys := make([]callKey, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.cap != b.cap {
			return a.cap < b.cap
		}
		if a.agent != b.agent {
			return a.agent < b.agent
		}
		if a.outcome != b.outcome {
			return a.outcome < b.outcome
		}
		return a.auth < b.auth
	})
	out := make([]sample, 0, len(keys))
	for _, k := range keys {
		out = append(out, sample{labels: []label{
			{"capability", k.cap}, {"agent", k.agent},
			{"outcome", k.outcome}, {"authorized", k.auth},
		}, value: float64(counts[k])})
	}
	return out
}

// grantSamples counts what is in force now. Expired grants are not a series:
// they authorize nothing, and a gauge that kept them would report reach that
// does not exist.
//
// Nor is a grant bound to a plugin build that no longer answers, for the
// same reason: upgrading or removing a plugin leaves every grant standing on
// it inside its window and covering no call, and the gauge went on counting
// each one — a dashboard's reach flat across an upgrade that had taken all
// of it away. Judged by Grant.ArtifactFrom against artifact, the registry's
// lookup, which is how grant list marks such a grant and how the gate
// refuses its calls; nil judges nothing, as the listing's boundBy does. One that
// a server open since before the upgrade honours still is reach, and is counted.
func grantSamples(artifact func(string) (string, bool)) []sample {
	grants, verr := grant.Load()
	if verr != nil {
		return nil
	}
	type key struct{ target, agent string }
	counts := map[key]int{}
	open, _ := session.List()
	now := time.Now()
	for _, g := range grants {
		if !g.Active(now) {
			continue
		}
		if artifact != nil && g.ArtifactFrom(artifact) != grant.ArtifactCurrent && len(rtagrant.HonouredStill(open, g)) == 0 {
			continue
		}
		counts[key{g.Target, g.Agent}]++
	}
	keys := make([]key, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].target != keys[j].target {
			return keys[i].target < keys[j].target
		}
		return keys[i].agent < keys[j].agent
	})
	out := make([]sample, 0, len(keys))
	for _, k := range keys {
		out = append(out, sample{
			labels: []label{{"capability", k.target}, {"agent", k.agent}},
			value:  float64(counts[k]),
		})
	}
	return out
}

// callsEver is the counter that has to survive retention.
//
// Its own function because it is one addition that is easy to get wrong in
// the direction nothing notices: counting only what the record still holds
// gives the right answer until the day a segment is dropped, and then falls.
// Prometheus reads a fall as a process restart and the graph loses the gap.
func callsEver(rep agentlog.Report) float64 {
	return float64(rep.Retired + int64(rep.Entries))
}
