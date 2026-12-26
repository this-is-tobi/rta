// Package sdktest is the conformance suite a plugin has to pass to be a
// correct rta plugin. It is a public package, and one call:
//
//	func TestConformance(t *testing.T) {
//		sdktest.Check(t, myplugin.Plugin(), sdktest.WithSource("."))
//	}
//
// WithSource is the one option every plugin wants: it has the suite read the
// plugin's own Go source too, for the hints a handler words at run time,
// which no declaration holds.
//
// The rules it enforces are the ones the host silently assumes and no
// renderer re-checks — an unreachable default, a view that cannot become
// JSON, a --dry-run that is not dry. Each one is here because it has already
// shipped broken at least once. The third is the one that cost most: an
// http write capability whose --dry-run performed the write and then
// described it.
//
// # What it does to your machine
//
// It runs your Read capabilities, once each, with their declared defaults,
// and one that is Detailed and declares keys on its rows once more for the
// detail page, which is where the TUI has them pressed.
// That is a real invocation: whatever they read, they read. A capability that
// should not be run unasked declares NoPreview — the same flag that keeps it
// off the TUI dashboard, for the same reason — and the suite skips it and
// says so, unless the test runs it with Preview, its inputs pointed at a
// fake.
//
// It never runs a Write or Destructive capability for real. Those are run
// with DryRun set, exactly once, against a temporary RTA_DATA_DIR, and the
// suite's job is to prove the directory did not change.
//
// # What it cannot see
//
// The inertness check watches a directory, so on its own it catches a dry run
// that writes to disk and nothing else. The `http post --dry-run` bug that
// motivates the rule sent an HTTP request; on-box, nothing had changed. A
// capability's connection inputs pointed at Nowhere(dir) in WithInputs is how
// the suite sees that too: a dry run that connects there fails
// RuleDryRunOffline, which one that reads the service to say what the call
// would reach waives with Skip and why. One that reaches some other address
// is still the author's problem to get right.
//
// # Testing one handler
//
// Run calls one capability the way rta does, for a test of what its handler
// answers; Check is for the rules every capability is held to.
package sdktest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// reporter is the failure surface the rules write to: testing.TB narrowed to
// the three methods they use. *testing.T satisfies it directly.
//
// It exists so that sdktest's own tests can assert that a broken plugin is
// *caught* — a conformance suite nobody has watched fail is a conformance
// suite that passes everything, and this one has to be trustworthy before
// strangers are told to depend on it.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
	Logf(format string, args ...any)
}

// Rule names one conformance rule, for Skip.
type Rule string

const (
	// RuleDeclaration: the plugin validates — no duplicate names, no default
	// the declared type or its options cannot hold. It is the registry's own
	// check at load time, so a plugin failing it does not load, and no Skip
	// waives it. Its notes, which a Skip does waive, say when a search keyword
	// adds nothing, when a capability offered to agents has an input only a
	// person at a terminal can give or a credential an agent is asked to fill
	// (a Secret that is not Local), and when a capability that is done again
	// each time it is called declares that running it again changes nothing.
	RuleDeclaration Rule = "declaration"
	// RuleViews: every view a capability returns survives the JSON encoding
	// every non-terminal surface uses.
	RuleViews Rule = "views"
	// RuleDryRun: a Write or Destructive capability run with --dry-run leaves
	// the data directory byte-identical.
	RuleDryRun Rule = "dry-run"
	// RuleDryRunOffline: a Write or Destructive capability run with --dry-run
	// opens no connection to the address Nowhere gives, where WithInputs aimed
	// one of its inputs there.
	//
	// A rule of its own so that waiving it leaves the data directory checked.
	// A dry run that reads the service to say what the call would reach —
	// which container a stop finds, how many objects a download copies — is
	// a preview worth its connection, and so is the read of a capability
	// classified Write for what it discloses, whose call changes nothing and
	// has nothing short of itself to show. Each says so with Skip and why.
	// What this rule is for is the dry run that sent the call it described.
	RuleDryRunOffline Rule = "dry-run-offline"
	// RuleVerbs: the last ID segment is a word the catalogue already uses.
	// Warning only: see checkVerbs for why an error would be wrong here.
	RuleVerbs Rule = "verbs"
	// RuleGrades: a status a capability returns, in a view.KindStatus column, has a
	// grade: its producer declared one (view.Status), or it leads with a word rta
	// knows (view.GradeOf). One with neither is drawn plain on every surface, however
	// bad the state it names is, and nothing there says so. A state that grades nothing
	// is declared as that, view.GradePlain. Skipped by capability ID, for a column of
	// words that somebody else chooses.
	RuleGrades Rule = "grades"
	// RuleRedaction: a view that declares a redacted field names one that
	// exists and says where the value can be read (a pair keyed
	// view.RevealKey) unless Skip states why the mask is permanent, a
	// capability that declares Reveals marks nothing Redacted, and a
	// capability that handles secrets declares one at all. A Read whose answer
	// has a key or column named like a credential and marks nothing is noted,
	// by its name alone — see checkRedaction.
	RuleRedaction Rule = "redaction"
	// RuleActions: what a capability declares the TUI may do with its result
	// holds against the result it returns — Copy names a column or key the
	// view has, and a key on a row or a node has a list to act on: the section
	// it names is one of that kind, and where it names none the page holds no
	// second. The rest of that declaration is Validate's.
	RuleActions Rule = "actions"
	// RuleSpelling: what the plugin declares — its summary, and each
	// capability's summary, description, inputs' help, and action and toggle
	// labels — spells nothing only a terminal can act on, a flag or an `rta …`
	// command line (see checkSpelling). Given WithSource, nor does a sentence
	// its source spells out, every call the source names through a naming
	// helper is one its reader can make, every setting it names through
	// SettingName or SettingTo is an input it declares Local, and every input
	// it gives through InputTo is one an agent gives as an argument (see
	// checkSource).
	// Skipped by capability ID, or by the plugin's name for its own summary;
	// the source has no waiver.
	RuleSpelling Rule = "spelling"
	// RuleWording: what an agent is shown of a capability — its summary and
	// agent text (Agent, or Description when there is none) and the help of each
	// input an agent can give — stays within 800 bytes and 160 per input,
	// speaks to nobody at a terminal, names no input an agent cannot give and
	// does not open by saying the summary again, and an input that is a length
	// of time says its unit. Notes, never failures: a summary written unlike the
	// catalogue's, the catalogue's word `limit` spelled another way, an Agent
	// text that is the Description, a time that is an Int where a Duration
	// would carry its unit, an input an agent is offered with no Help. Skipped
	// by capability ID.
	RuleWording Rule = "wording"
	// RuleService: a capability that declares a connection takes it from a
	// plugin.Service — every input with an Endpoint role came out of one's
	// Fields, and every input that did keeps the name, type, key, role and Local
	// it was declared with (see checkService). Skipped by capability ID, or by
	// the plugin's name for every capability it has, since they share one
	// connection. A Skip that exempts nothing fails, so an exemption goes when
	// the connection it was written for does.
	RuleService Rule = "service"
	// RuleCodes: an error code the plugin's source spells out names a refused
	// credential in a word the host does not read — `.forbidden`,
	// `.unauthorized` or `.unauthenticated` — where `.denied` (the account is
	// known and may not do this) or `.auth.failed` (it was not accepted) is
	// what a dashboard stops running a tile on. Notes, never failures, and
	// only given WithSource, which is where a code is read from: a literal
	// belongs to no capability, so no Skip waives it.
	RuleCodes Rule = "codes"
)

// runTimeout bounds one capability. A handler that ignores ctx would
// otherwise hang the whole suite on a plugin author's laptop with no clue as
// to which capability did it.
const runTimeout = 30 * time.Second

// Option configures Check.
type Option func(*config)

type config struct {
	inputs   func(dir string) map[string]map[string]any
	skips    map[Rule]map[string]string
	previews map[string]string
	source   string
}

// WithInputs supplies values for capabilities the suite cannot drive from
// their declared defaults — anything with a required input that has none.
// Without it those capabilities are skipped, which is reported but is not
// coverage: `note.add` is precisely the kind of capability the dry-run rule
// exists for, and it needs a title.
//
// The function is called once, before anything runs, with the temporary
// directory the suite watches (also RTA_DATA_DIR for the duration). Writing a
// fixture there and pointing an input at it is the supported way to test a
// capability that edits a file: a dry run that touches the fixture is then
// caught by the same check that watches the data directory.
//
// The outer key is a capability ID; the inner map is merged over the declared
// defaults, exactly as a surface's collected values are.
func WithInputs(f func(dir string) map[string]map[string]any) Option {
	return func(c *config) { c.inputs = f }
}

// Skip opts one capability out of one rule, or the whole plugin, named by its
// own name, out of a rule that says it takes one (RuleSpelling, RuleService).
//
// The reason is required, a Skip without one fails, and it is printed on every
// run. An opt-out nobody can read is how a rule quietly stops applying to a
// plugin — the suite would go green for years while the thing it was checking
// rotted — so the cost of silencing a rule is a line of test output saying which
// rule, which capability, and why.
func Skip(rule Rule, capabilityID, why string) Option {
	return func(c *config) {
		if c.skips[rule] == nil {
			c.skips[rule] = map[string]string{}
		}
		c.skips[rule][capabilityID] = why
	}
}

// Preview runs one NoPreview capability, which the suite otherwise leaves
// alone, with the inputs WithInputs gives it.
//
// NoPreview says that running the capability unasked has a cost — an overview
// page reads a service across a dozen calls — and the suite is an unasked run.
// Skipped, it is checked by no rule a run holds, and a page is where most
// sections, actions and warnings are. A test that points the capability's
// connection inputs at a fake has taken the cost away, and says so here.
//
// The reason is required, and printed on every run, as Skip's is: a
// capability its declaration says not to run unasked was run, and the record
// says why that was all right.
func Preview(capabilityID, why string) Option {
	return func(c *config) {
		if c.previews == nil {
			c.previews = map[string]string{}
		}
		c.previews[capabilityID] = why
	}
}

// Check runs every conformance rule against p and reports failures on t.
//
// It is the whole API. A plugin that passes this is a correct plugin; a
// plugin that does not is broken on at least one of the four surfaces, and
// the message says which rule and which capability.
//
// It sets RTA_DATA_DIR for the duration, so the test that calls it must not
// be parallel.
func Check(t *testing.T, p plugin.Plugin, opts ...Option) {
	t.Helper()

	cfg := config{skips: map[Rule]map[string]string{}}
	for _, o := range opts {
		o(&cfg)
	}

	// A fresh data directory per run, so a capability that legitimately
	// writes on a *real* invocation cannot leave state that makes the next
	// run's dry-run comparison pass for the wrong reason.
	dir := t.TempDir()
	t.Setenv("RTA_DATA_DIR", dir)
	openNowhere(t, dir)

	var inputs map[string]map[string]any
	if cfg.inputs != nil {
		inputs = cfg.inputs(dir)
	}

	for _, line := range skipLines(cfg) {
		t.Log(line)
	}
	checkAll(t, p, cfg, dir, inputs)
}

// checkAll is every rule, in the order Check runs them, once Check has set
// up the directory they are run against: apart from Check so a test can hand
// it a plugin that breaks one and read what it says, where a *testing.T that
// failed would fail the test itself.
func checkAll(t reporter, p plugin.Plugin, cfg config, dir string, inputs map[string]map[string]any) {
	t.Helper()

	// A plugin that does not validate is not driven. Validate is what
	// guarantees every capability has a handler at all, so running one anyway
	// turns a legible "nil handler" into a nil-pointer panic and a stack
	// trace, which is a worse answer to the same question.
	if !checkDeclaration(t, p) {
		return
	}
	checkGivenInputs(t, p, inputs)
	checkSkips(t, p, cfg)
	checkPreviews(t, p, cfg)
	checkVerbs(t, p, cfg)
	checkKeywords(t, p, cfg)
	checkTitles(t, p, cfg)
	checkReach(t, p, cfg)
	checkService(t, p, cfg)
	checkAgentSecrets(t, p, cfg)
	checkRepeats(t, p, cfg)
	checkSpelling(t, p, cfg)
	checkWording(t, p, cfg)
	if cfg.source != "" {
		checkSource(t, p, cfg.source)
	}

	seen := drive(t, p, cfg, dir, inputs)
	checkViews(t, seen, cfg)
	checkGrades(t, seen, cfg)
	checkRedaction(t, seen, cfg)
	checkActions(t, seen, cfg)
}

// checkGivenInputs holds what WithInputs names to what p declares. A key that
// names no capability, or an input its capability does not declare, reaches
// nothing, and said nothing: the scaffold's entry kept supplying the
// capability an author had renamed, and the one it had become was driven
// without it — or, needing it, not at all — with the suite green.
//
// A failure rather than a note, since it is the test that is wrong and not the
// plugin, and the coverage it costs is the reason the option exists.
//
// Only the keys in p's own namespace are p's: one map can supply a catalogue
// of plugins, each checked against it in turn, as rta checks its built-ins.
// A key whose namespace is no plugin's at all is the catalogue's test to
// catch, since no single plugin's check can tell it from another plugin's.
func checkGivenInputs(t reporter, p plugin.Plugin, inputs map[string]map[string]any) {
	t.Helper()
	caps := make(map[string]plugin.Capability, len(p.Capabilities))
	for _, c := range p.Capabilities {
		caps[c.ID] = c
	}
	ids := make([]string, 0, len(inputs))
	for id := range inputs {
		if strings.HasPrefix(id, p.Name+".") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		c, ok := caps[id]
		if !ok {
			t.Errorf("sdktest: WithInputs names %q, which is no capability of %s, so its values reach nothing",
				id, p.Name)
			continue
		}
		names := make([]string, 0, len(inputs[id]))
		for name := range inputs[id] {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !takes(c, name) {
				t.Errorf("sdktest: WithInputs gives %s an input %q it does not declare, so the value reaches nothing",
					id, name)
			}
		}
	}
}

// takes reports whether a call of c can carry a value named name: an input c
// declares, or the host's own "detail" on a capability that draws one.
func takes(c plugin.Capability, name string) bool {
	for _, f := range c.Inputs {
		if f.Name == name {
			return true
		}
	}
	return name == "detail" && c.Detailed
}

// waivable is every rule a Skip can waive. RuleCodes is not one: what it
// notes is a literal in the source, which belongs to no capability.
var waivable = []Rule{RuleDeclaration, RuleViews, RuleDryRun, RuleDryRunOffline, RuleVerbs,
	RuleGrades, RuleRedaction, RuleActions, RuleSpelling, RuleWording, RuleService}

// byPlugin is the rules a Skip waives by p's own name as well as by a
// capability's ID: for its summary, and for the one connection its capabilities
// share.
var byPlugin = []Rule{RuleSpelling, RuleService}

// checkSkips holds what Skip names to what p declares, as checkGivenInputs
// holds WithInputs: a Skip of a rule no Skip waives, or of an ID under p's
// name that is none of p's capabilities, waives nothing — p's own name aside,
// for the rules that take it (byPlugin). Its line was printed on
// every run all the same, so a waiver a rename left behind kept an exemption
// on the record for a capability that no longer existed, while the one it
// had become was held to the rule.
//
// Only IDs under p's name are p's, for checkGivenInputs' reason.
func checkSkips(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()
	declared := make(map[string]bool, len(p.Capabilities))
	for _, c := range p.Capabilities {
		declared[c.ID] = true
	}
	for _, rule := range slices.Sorted(maps.Keys(cfg.skips)) {
		for _, id := range slices.Sorted(maps.Keys(cfg.skips[rule])) {
			if id != p.Name && !strings.HasPrefix(id, p.Name+".") {
				continue
			}
			switch {
			case !slices.Contains(waivable, rule):
				t.Errorf("sdktest: Skip names %q for %s, which is no rule a Skip waives, so it waives nothing",
					rule, id)
			case !declared[id] && (id != p.Name || !slices.Contains(byPlugin, rule)):
				t.Errorf("sdktest: %s: Skip names %q, which is no capability of %s, so it waives nothing",
					rule, id, p.Name)
			case unexplained(cfg.skips[rule][id]):
				t.Errorf("sdktest: %s: Skip exempts %s and gives no reason: say why the rule does not hold there, "+
					"since the line is all anybody has to tell whether it still does", rule, id)
			}
		}
	}
}

// unexplained reports whether why, the reason an exemption was given for, says
// nothing.
func unexplained(why string) bool { return strings.TrimSpace(why) == "" }

// checkPreviews holds each Preview to a capability it makes the suite run. One
// naming no capability of p runs nothing, and one naming a capability the
// suite runs anyway — a read without NoPreview, or a write, which is always
// run once as a dry run — says nothing: either is the test's mistake, and
// left alone it outlives the capability it was written for. Only the IDs in
// p's own namespace are p's, as with Skip.
func checkPreviews(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()
	caps := make(map[string]plugin.Capability, len(p.Capabilities))
	for _, c := range p.Capabilities {
		caps[c.ID] = c
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.previews)) {
		if !strings.HasPrefix(id, p.Name+".") {
			continue
		}
		c, ok := caps[id]
		switch {
		case !ok:
			t.Errorf("sdktest: Preview names %q, which is no capability of %s, so it runs nothing", id, p.Name)
		case !c.NoPreview || c.Safety == plugin.Write || c.Safety == plugin.Destructive:
			t.Errorf("sdktest: Preview names %s, which the suite runs without it, so it says nothing", id)
		case unexplained(cfg.previews[id]):
			t.Errorf("sdktest: Preview runs %s and gives no reason: say why running it unasked is all right here", id)
		}
	}
}

// skipLines renders the declared opt-outs, and the NoPreview capabilities run
// all the same, in a stable order, because test output that reorders itself
// between runs cannot be diffed.
func skipLines(cfg config) []string {
	var out []string
	for rule, ids := range cfg.skips {
		for id, why := range ids {
			out = append(out, fmt.Sprintf("sdktest: %s: %s skipped — %s", rule, id, why))
		}
	}
	for id, why := range cfg.previews {
		out = append(out, fmt.Sprintf("sdktest: %s run although it declares NoPreview — %s", id, why))
	}
	sort.Strings(out)
	return out
}

// observed is one capability invocation and what came back from it.
type observed struct {
	cap plugin.Capability
	// view is its answer, nil for a call that has none: a failure can carry one
	// (plugin.AnsweredError).
	view view.View
	err  error
	// dry says the view is a dry run's: what the capability would do, which
	// is not the answer it gives when it does it.
	dry bool
	// page says the view is the detail page the TUI opens the capability on,
	// run for the keys on its rows (readsDetail) and held to nothing else: what
	// Copy, Primary and the marks of a secret are about is the answer a script,
	// a pipe and an agent are given.
	page bool
	// limit is how many rows the call asked for, 0 for one that takes no limit
	// (checkGoesOn).
	limit int
}

// readsDetail reports whether c is run a second time for its detail page: it has
// one, a key of it acts on a row or a node there, and the test did not ask for the
// page itself. The TUI opens a Detailed capability on that page, so a key held to
// the list alone was held to an answer nobody presses it on.
func readsDetail(c plugin.Capability, req plugin.Request, cfg config) bool {
	_, given := req.Values()["detail"]
	return c.Detailed && !given && !cfg.skipped(RuleActions, c.ID) && slices.ContainsFunc(c.Actions, onALine)
}

// onALine reports whether a is a key on a row of a table or on a node of a tree.
func onALine(a plugin.Action) bool {
	return a.Source == plugin.ActionRow || a.Source == plugin.ActionNode
}

func (c config) skipped(rule Rule, id string) bool {
	_, ok := c.skips[rule][id]
	return ok
}

// drive invokes every capability the suite is allowed to invoke and collects
// the results the view rules then read.
//
// Read capabilities run as themselves. Write and Destructive capabilities run
// with DryRun set and are watched: the directory around them must be
// unchanged afterwards. Nothing Write runs for real, or twice — a conformance
// suite that mutates the machine it is checking would be a worse bug than any
// it could find — and a Read runs twice only for its detail page (readsDetail).
func drive(t reporter, p plugin.Plugin, cfg config, dir string, inputs map[string]map[string]any) []observed {
	t.Helper()

	var out []observed
	for _, c := range p.Capabilities {
		mutating := c.Safety == plugin.Write || c.Safety == plugin.Destructive
		rule := RuleViews
		if mutating {
			rule = RuleDryRun
		}
		if cfg.skipped(rule, c.ID) {
			continue
		}

		// NoPreview is the capability saying that running it unasked has a
		// cost — a network round trip, an unbounded scan. This suite is an
		// unasked run, so it is the same answer, unless the test ran it with
		// Preview, its inputs pointed somewhere the cost is not paid.
		if _, previewed := cfg.previews[c.ID]; c.NoPreview && !mutating && !previewed {
			t.Logf("sdktest: %s: %s not run — NoPreview (running it unasked has a cost)", rule, c.ID)
			continue
		}

		req := request(c, inputs[c.ID], mutating)
		if missing := missingRequired(c, req.Values()); len(missing) > 0 {
			// A read that cannot be driven is a coverage gap. A *mutating* one
			// is this suite failing at the only job it has ever caught anything
			// doing: RuleDryRun exists because `http post --dry-run` and then
			// `net.send --dry-run` both shipped performing the act they
			// promised to describe, and a capability that is never driven has
			// never been asked. Reported as a pass, that is worse than no rule
			// at all — the external plugins each called Check, each went green,
			// and behind it six handlers wrote to remote systems under
			// --dry-run. Almost every mutating capability names a required
			// bucket, path or key, so "no inputs supplied" is the normal state
			// rather than an edge, which is exactly why it cannot be a log
			// line. An author who genuinely cannot supply one says so with
			// Skip, and that exemption is then on the record.
			if mutating {
				t.Errorf("sdktest: %s: %s was never run — no value for required input %s. "+
					"Supply one with sdktest.WithInputs, or state why not with "+
					"sdktest.Skip(sdktest.RuleDryRun, %q, …): an undriven capability has not been checked.",
					rule, c.ID, strings.Join(missing, ", "), c.ID)
				continue
			}
			t.Logf("sdktest: %s: %s not run — no value for required input %s; supply one with sdktest.WithInputs",
				rule, c.ID, strings.Join(missing, ", "))
			continue
		}

		// The check the host puts in front of every handler it registers
		// (plugin.GuardInputs), so the suite runs what the host would run.
		// Without it a WithInputs value outside a field's range or options
		// reached the handler here — `limit: 0` on a field bounded 1..100 —
		// while `rta` refuses it before the handler runs, and the suite
		// reported on a call that cannot happen. Refused, it is a capability
		// the suite did not drive, and said so the way a missing required
		// input is.
		if verr := refused(c, req); verr != nil {
			if mutating {
				t.Errorf("sdktest: %s: %s was never run — the host refuses the inputs supplied: %s. "+
					"Supply values its declaration accepts with sdktest.WithInputs.",
					rule, c.ID, verr.Message)
				continue
			}
			t.Logf("sdktest: %s: %s not run — the host refuses the inputs supplied: %s",
				rule, c.ID, verr.Message)
			continue
		}

		var before snapshot
		watch := watching(dir)
		if mutating {
			var err error
			if before, err = snap(dir); err != nil {
				t.Errorf("sdktest: %s: %s: snapshotting %s: %v", RuleDryRun, c.ID, dir, err)
				continue
			}
			// What the reads before it sent is theirs to send.
			if watch != nil {
				if _, err := watch.reached(); err != nil {
					t.Errorf("sdktest: %s: %s: %v", RuleDryRun, c.ID, err)
					continue
				}
			}
		}

		// Read as the plugin's server reads it (plugin.Outcome): a handler
		// returning a nil *view.Error as its error has answered, and its view
		// is what the host renders. Taken for a failure here, every rule on
		// the view skipped the one capability whose view reaches every
		// surface unchecked.
		v, err := answer(c, req)
		out = append(out, observed{cap: c, view: v, err: err, dry: mutating, limit: req.Int("limit")})

		if !mutating {
			if readsDetail(c, req, cfg) {
				v, err := answer(c, req.With(map[string]any{"detail": true}))
				out = append(out, observed{cap: c, view: v, err: err, page: true})
			}
			continue
		}
		after, serr := snap(dir)
		if serr != nil {
			t.Errorf("sdktest: %s: %s: snapshotting %s: %v", RuleDryRun, c.ID, dir, serr)
			continue
		}
		// A waived capability's connections are left for the next one's
		// count to take as a read's, which is what they were.
		if watch != nil && !cfg.skipped(RuleDryRunOffline, c.ID) {
			// The data directory is what a dry run must leave alone on this
			// machine, and the service is what it must leave alone elsewhere.
			switch dialled, err := watch.reached(); {
			case err != nil:
				t.Errorf("sdktest: %s: %s: %v", RuleDryRunOffline, c.ID, err)
			case dialled > 0:
				t.Errorf("sdktest: %s: %s connected to the address sdktest.Nowhere gives under --dry-run "+
					"(%d %s): a dry run reports what the call would do and sends nothing. One that reads "+
					"the service to say what the call would reach says so with "+
					"sdktest.Skip(sdktest.RuleDryRunOffline, %q, why)",
					RuleDryRunOffline, c.ID, dialled, format.Plural(dialled, "connection", "connections"), c.ID)
			}
		}
		if diff := before.diff(after); len(diff) > 0 {
			// The whole point of --dry-run is that it is safe to run on
			// something you care about. `http post --dry-run` shipped sending
			// the request and then reporting what "would" happen, which is
			// worse than having no dry run at all.
			t.Errorf("sdktest: %s: %s changed the data directory under --dry-run: %s",
				RuleDryRun, c.ID, strings.Join(diff, ", "))
		}
		// A dry run that returns neither a view nor a coded error has told
		// the caller nothing, which is the same outcome as not implementing
		// one — only harder to notice.
		if v == nil && err == nil {
			t.Errorf("sdktest: %s: %s returned nothing under --dry-run; report what would happen",
				RuleDryRun, c.ID)
		}
	}
	return out
}

// request is the Request rta hands c's handler for values typed at a terminal:
// the declared defaults laid under them, as every surface lays them
// (plugin.Resolve), and the CLI as the surface asking.
//
// No Config and no Profile: a run of the suite has no operator, and therefore
// neither a configuration file nor a named connection. A capability that only
// works once somebody has written one is a capability this suite should see
// failing. SurfaceCLI, not SurfaceUnknown: the suite stands in for a person at
// a terminal running --dry-run, and a capability that refuses a surface (git's
// remote reads refuse MCP) must be asked as the surface it is meant to serve.
func request(c plugin.Capability, values map[string]any, dryRun bool) plugin.Request {
	return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), dryRun, false).
		WithSurface(plugin.SurfaceCLI)
}

// outcome is what c answers req, read as the runtime reads it (plugin.Outcome).
func outcome(ctx context.Context, c plugin.Capability, req plugin.Request) (view.View, error) {
	v, err := c.Run(ctx, req)
	return plugin.Outcome(req.Surface().Exits(), v, err)
}

// answer is outcome within the time a run of the suite has. A failure that carries its
// answer has both held to the rules.
func answer(c plugin.Capability, req plugin.Request) (view.View, error) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	v, err := outcome(ctx, c, req)
	var answered *plugin.AnsweredError
	if errors.As(err, &answered) {
		v = answered.View
	}
	return v, err
}

// Run calls p's capability id as rta runs it for a person at a terminal, for a
// test of what its handler answers: values as they were typed, with the
// declared defaults under them; refused as rta refuses a call before any
// handler runs, a required input missing or a value outside what its field
// declares; and the answer read as the host reads it. The suite drives every
// capability the same way.
//
// plugin.NewRequest(values, …) alone hands the handler the zero value for
// every input it declares a default for, a call no surface ever makes, so a
// test written on it passes for a handler that breaks the first time
// somebody runs it.
func Run(ctx context.Context, p plugin.Plugin, id string, values map[string]any, dryRun bool) (view.View, error) {
	for _, c := range p.Capabilities {
		if c.ID != id {
			continue
		}
		req := request(c, values, dryRun)
		if verr := refused(c, req); verr != nil {
			return nil, verr
		}
		return outcome(ctx, c, req)
	}
	return nil, fmt.Errorf("sdktest.Run: %s has no capability %q", p.Name, id)
}

// missing is the inputs the host never runs a plugin's handler without: the required
// ones, and one marked Piped, which the CLI reads from a pipe before the handler runs
// and refuses the call for when there is none. A run of the suite has no pipe.
func missing(c plugin.Capability, values map[string]any) []plugin.Field {
	return plugin.Missing(c, values, plugin.SurfaceMCP)
}

// refused is the host's refusal of req before any handler runs, or nil.
func refused(c plugin.Capability, req plugin.Request) *view.Error {
	if left := missing(c, req.Values()); len(left) > 0 {
		return plugin.MissingInput(c, left[0], req.Surface())
	}
	return plugin.CheckInputs(c, req)
}

// missingRequired names the required inputs that have no value, which is what
// makes a capability undrivable rather than broken. "No value" is the host's
// (missing): a WithInputs value of "" for a required input is one rta refuses
// before the handler, so the suite does not drive it on the handler's behalf.
func missingRequired(c plugin.Capability, values map[string]any) []string {
	fields := missing(c, values)
	missing := make([]string, 0, len(fields))
	for _, f := range fields {
		missing = append(missing, f.Name)
	}
	return missing
}

// snapshot maps a path relative to the watched directory onto a digest of
// what is there.
type snapshot map[string]string

const dirMarker = "<dir>"

func snap(root string) (snapshot, error) {
	s := snapshot{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			s[rel] = dirMarker
			return nil
		}
		// Content, not mtime: a handler that rewrites a file with identical
		// bytes has still not changed anything, and a suite that failed on
		// that would teach authors to distrust it.
		b, rerr := os.ReadFile(path) //nolint:gosec // the walk is over a directory this suite created and owns
		if rerr != nil {
			return rerr
		}
		sum := sha256.Sum256(b)
		s[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if os.IsNotExist(err) {
		return s, nil
	}
	return s, err
}

// diff describes what changed, path by path. "the directory differs" would
// send the author looking; naming the file usually ends the search.
func (before snapshot) diff(after snapshot) []string {
	var out []string
	for path, sum := range after {
		old, existed := before[path]
		switch {
		case !existed:
			out = append(out, "created "+path)
		case old != sum:
			out = append(out, "rewrote "+path)
		}
	}
	for path := range before {
		if _, still := after[path]; !still {
			out = append(out, "removed "+path)
		}
	}
	sort.Strings(out)
	return out
}

// walkViews visits v and, for a Sections, every view nested inside it. The
// contract's composability is what makes this necessary: a rule that only
// looked at the top-level view would stop applying the moment a capability
// grew a detail page out of the views it already had.
func walkViews(v view.View, visit func(view.View)) {
	if v == nil {
		return
	}
	visit(v)
	if s, ok := v.(view.Sections); ok {
		for _, item := range s.Items {
			walkViews(item.View, visit)
		}
	}
}

// jsonName reports a stable label for a view inside a result, for messages
// that would otherwise say "a view".
func jsonName(c plugin.Capability, v view.View) string {
	return fmt.Sprintf("%s (%s)", c.ID, view.TypeOf(v))
}

// marshal is the exact encoding the JSON and YAML outputs and the MCP bridge
// all go through, redaction included.
func marshal(v view.View) ([]byte, error) {
	return view.Marshal(view.Envelope{View: view.Redact(v)})
}
