package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The sweeping half of the plugin commands: `upgrade`, `untrust` and `remove`
// applied to everything rather than to one name.
//
// What they have in common is the reason they are allowed to exist at all.
// Each either re-verifies a decision the operator already made (upgrade: these
// bytes replace bytes you approved, and the declaration diff is checked) or
// withdraws one (untrust, remove). None of them manufactures consent, which is
// why `rta plugin trust --all` and `rta plugin access add --all` are absent and
// should stay absent: "this binary may run" and "this binary may read my
// kubeconfig" are the two questions the whole boundary is built to make
// somebody answer one artifact at a time.

// bulkScope resolves the one-or-all grammar these commands share, in the shape
// `profile repin` already settled: a name, or --all, and never both. A bulk
// flag that silently won an argument with an explicit name would be the worst
// of the three available behaviours.
func bulkScope(cmd *cobra.Command, args []string, all bool, code, verb, example string) (string, *view.Error) {
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	if name == "" && !all {
		return "", view.Errorf(code, "name a plugin, or pass --all to %s every one of them", verb).
			WithHint("`" + cmd.CommandPath() + " " + example + "`, or `" + cmd.CommandPath() + " --all`")
	}
	if name != "" && all {
		return "", view.Errorf(code,
			"a plugin name and --all say two different things about which plugins to touch").
			WithHint("drop one or the other")
	}
	return name, nil
}

// upgradeAllView turns a sweep into the page an operator reads afterwards.
//
// The table's last column is the only place the three outcomes are told apart,
// so it says which of them happened in words rather than by the absence of
// something: a plugin held back by the guard that rendered like an upgraded
// one would be the guard failing silently, and one that rendered like a
// failure would send somebody debugging an index that is fine.
//
// Held-back plugins carry their reasons into Warnings rather than being
// summarised into a count, because the reasons are the entire point of holding
// them back. Pointing at another command to see them would be handing over the
// answer in instalments — what withOthers exists to avoid one layer down.
//
// left is what the moved plugins left behind (sweepLeftBehind), a section of
// its own under the table for the same reason: the sweep's page was the table
// alone, while `upgrade <name>` named the profiles and the section pinned to
// the old build, so the command that moves every plugin at once was the one
// that said nothing of what they left.
func upgradeAllView(outcomes []plugindist.UpgradeOutcome, left []view.Pair, dryRun bool) (view.View, *view.Error) {
	if len(outcomes) == 0 {
		return view.Text{Body: "no plugin is installed"}, nil
	}

	moved, held, back := "upgraded", "held back — would gain authority", "held back — older than installed"
	if dryRun {
		moved, held, back = "would upgrade", "would be held back — would gain authority",
			"would be held back — older than installed"
	}

	t := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Version"},
		{Name: "Digest"}, {Name: "Result"}}}
	var warnings []view.Error
	var heldNames, failedNames []string
	var failed []error

	for _, o := range outcomes {
		switch {
		case o.Problem != nil:
			failedNames = append(failedNames, o.Name)
			t.Rows = append(t.Rows, []string{o.Name, "", "", "failed"})
			failed = append(failed, fmt.Errorf("plugin %s: %w", o.Name, o.Problem))
		case o.Older:
			// Before the authority case: nothing was fetched, so there is no
			// declaration to have widened, and a move back is asked about by
			// name, never taken by a sweep.
			heldNames = append(heldNames, o.Name)
			t.Rows = append(t.Rows, []string{o.Name,
				o.FromVersion + " → " + o.Version,
				registry.ShortDigest(o.FromDigest) + " (kept)", back})
			warnings = append(warnings, *view.Errorf(plugindist.CodeDowngrade,
				"%s was not moved back: index %s now claims %s, older than the %s installed",
				o.Name, o.Index, o.Version, o.FromVersion).
				WithHint("`rta plugin upgrade " + o.Name + " --dry-run` shows what moving it back would " +
					"change; the same command without it asks first"))
		case o.Skipped():
			heldNames = append(heldNames, o.Name)
			t.Rows = append(t.Rows, []string{o.Name,
				o.FromVersion + " → " + o.Version,
				registry.ShortDigest(o.FromDigest) + " (kept)", held})
			warnings = append(warnings, *view.Errorf("plugin.upgrade.authority",
				"%s was not upgraded: %s", o.Name, fewWidenings(o.Widenings)).
				WithHint("`rta plugin upgrade " + o.Name + " --dry-run` shows the whole declaration " +
					"diff; the same command without it upgrades once you have read the change"))
		case o.UpToDate:
			t.Rows = append(t.Rows, []string{o.Name, o.Version,
				registry.ShortDigest(o.Digest), "up to date"})
		default:
			t.Rows = append(t.Rows, []string{o.Name,
				o.FromVersion + " → " + o.Version,
				registry.ShortDigest(o.FromDigest) + " → " + registry.ShortDigest(o.Digest), moved})
			// What the build it moved to declares and this rta will not run, which
			// the receipt of `upgrade <name>` says: a capability somebody used
			// yesterday may be one of them, and the row reads as done.
			warnings = append(warnings, fewRefusedWarnings(o.Name, o.Refused)...)
			if p := o.Cleared.Problem; p != nil {
				warnings = append(warnings, *notAllRemoved(o.Name, p).WithHint("`rta plugin prune` removes the rest"))
			}
		}
	}
	// Once, and of whom: an upgrade of rta itself stops every plugin that is too old for it in
	// the same words, and they do not say which plugin they are about.
	for _, p := range groupProblems(failed) {
		if said, ok := p.coded(); ok {
			warnings = append(warnings, said)
		}
	}

	v := view.View(t)
	items := []view.Section{{ID: "upgrades", Title: "Upgrades", View: t}}
	if len(left) > 0 {
		items = append(items, view.Section{ID: "left-behind", Title: "Left behind", View: view.KeyValue{Pairs: left}})
	}
	if old := sweepCleared(outcomes, dryRun); len(old) > 0 {
		items = append(items, view.Section{ID: "old-builds", Title: "Old builds", View: view.KeyValue{Pairs: old}})
	}
	if len(items) > 1 || len(warnings) > 0 {
		v = view.Sections{Items: items, Warnings: warnings}
	}
	if len(heldNames) == 0 && len(failedNames) == 0 {
		return v, nil
	}

	// Rendered first, then refused: the page is the answer, and the error
	// exists so a sweep that did not finish does not exit 0 into a pipeline
	// that takes silence for success.
	// In the tense of the run: a dry run held nothing back and upgraded
	// nothing, and said both as done. A failure is one either way — the
	// preview failed too.
	heldWord := "held back"
	hint := "every other plugin was upgraded; the warnings above say what stopped these"
	if dryRun {
		heldWord = "would be held back"
		hint = "every other plugin would be upgraded; the warnings above say what would stop these"
	}
	var parts []string
	if len(heldNames) > 0 {
		parts = append(parts, fmt.Sprintf("%s %s (%s)",
			format.Count(len(heldNames), "plugin", "plugins"), heldWord, strings.Join(heldNames, ", ")))
	}
	if len(failedNames) > 0 {
		parts = append(parts, fmt.Sprintf("%s failed (%s)",
			format.Count(len(failedNames), "plugin", "plugins"), strings.Join(failedNames, ", ")))
	}
	return v, view.Errorf("plugin.upgrade.incomplete", "%s", strings.Join(parts, ", ")).WithHint(hint)
}

// fewWidenings is the changes a sweep holds one plugin back for, the first few and
// then how many more. The plugin is who says how many there are, and the page is about
// every plugin; the hint beside it has the command that shows them all.
func fewWidenings(widenings []string) string {
	const most = 8
	if len(widenings) <= most {
		return strings.Join(widenings, "; ")
	}
	return strings.Join(widenings[:most], "; ") + "; and " +
		format.Count(len(widenings)-most, "more change", "more changes")
}

// sweepCleared is clearedPairs for a whole sweep, added up: which builds went is
// in the receipt of one plugin, and here what counts is how many and how much.
func sweepCleared(outcomes []plugindist.UpgradeOutcome, dryRun bool) []view.Pair {
	var plugins, removed, approved int
	var freed int64
	var waiting []string
	for _, o := range outcomes {
		if n := len(o.Cleared.Removed); n > 0 {
			plugins++
			removed += n
			approved += len(o.Cleared.Approved)
			freed += o.Cleared.Bytes
		}
		if len(o.Cleared.InUse) > 0 {
			waiting = append(waiting, o.Name)
		}
	}
	var pairs []view.Pair
	if removed > 0 {
		key := "removed"
		if dryRun {
			key = "would be removed"
		}
		pairs = append(pairs, view.Pair{Key: key, Value: format.Count(removed, "build", "builds") + " of " +
			format.Count(plugins, "plugin", "plugins") + approvalsGone(removed, approved) + ", " + format.Bytes(freed)})
	}
	if len(waiting) > 0 {
		pairs = append(pairs, view.Pair{Key: "still in use", Value: "an open rta runs an old build of " +
			format.And(waiting) + "; `rta plugin prune` removes what is left once it is closed"})
	}
	return pairs
}

// sweepLeftBehind is leftBehind for every plugin the sweep moved, each line
// keyed by the plugin it is about rather than by what it is: one plugin's
// receipt is about the one, and a sweep's is read a plugin at a time. A plugin
// held back still runs the build all of it is bound to, so it left nothing.
func sweepLeftBehind(outcomes []plugindist.UpgradeOutcome, dryRun bool) []view.Pair {
	var pairs []view.Pair
	for _, o := range outcomes {
		if o.Problem != nil || o.Skipped() || o.UpToDate {
			continue
		}
		for _, p := range leftBehind(o.Upgraded, dryRun) {
			pairs = append(pairs, view.Pair{Key: o.Name, Value: p.Value})
		}
	}
	return pairs
}

func runPluginUpgradeAll(cmd *cobra.Command, opts *globalOpts, index string) error {
	// The sweep goes through what the record lists, and a record that cannot
	// be read lists nothing: refused here, or the answer is "no plugin is
	// installed" over every plugin it holds.
	if _, verr := plugindist.ReadLockForChange(); verr != nil {
		return verr
	}
	sweep := upgradeEveryPlugin
	if opts.dryRun {
		sweep = previewUpgradeEveryPlugin
	}
	var over, all atomic.Int64
	answered := whileItWorks(cmd, opts, func() string {
		return fmt.Sprintf("%d of %d plugins checked", over.Load(), all.Load())
	})
	outcomes := sweep(cmd.Context(), index, func(done, of int) {
		all.Store(int64(of))
		over.Store(int64(done))
	})
	answered()
	v, verr := upgradeAllView(outcomes, sweepLeftBehind(outcomes, opts.dryRun), opts.dryRun)
	if renderErr := renderView(cmd, opts, v); renderErr != nil {
		return renderErr
	}
	// Beside the table and not in it, so the answer a script reads keeps its shape,
	// and only for a person: "up to date" on a row is about the copy of the index
	// that was read, which `upgrade <name>` says in its own receipt.
	if opts.output == "pretty" && slices.ContainsFunc(outcomes, func(o plugindist.UpgradeOutcome) bool {
		return o.Problem == nil && o.UpToDate
	}) {
		fmt.Fprintln(cmd.ErrOrStderr(), charset.Shown(os.Getenv, "up to date by each index "+asLastUpdated))
	}
	if verr != nil {
		return verr
	}
	return nil
}

// runPluginUntrustAll withdraws every approval in the operator's own record.
//
// The system root's entries are left alone and not counted: rta reads that
// file and never writes it, so sweeping into it would produce a per-entry
// refusal for every one of them and a report that claims less than it did.
//
// Nor are they all marked System in Load: an artifact the image trusts and
// the operator trusted or allowed as well is the operator's entry there, and
// is withdrawn with the rest — while the image's entry underneath keeps it
// loading. Each withdrawal is checked against the system root afterwards,
// so the answer counts those among what was left alone and says they still
// load, rather than that none of them will.
func runPluginUntrustAll(cmd *cobra.Command, opts *globalOpts) error {
	if !opts.dryRun && !opts.yes {
		proceed, err := confirmByPreview(cmd.Context(), cmd, opts, func() error { return runPluginUntrustAll(cmd, opts) })
		if err != nil {
			return err
		}
		if !proceed {
			return &view.Error{
				Code:    CodeConfirmRequired,
				Message: "withdrawing trust from every plugin artifact needs confirmation",
				Hint:    "re-run with --yes to confirm, or --dry-run to preview",
			}
		}
	}
	remove := plugintrust.Remove
	if opts.dryRun {
		remove = plugintrust.PreviewRemove
	}
	total, own, still, system := 0, 0, 0, 0
	var names []string
	for _, e := range plugintrust.Load().Entries() {
		if e.System {
			system++
			continue
		}
		n, verr := remove(e.Digest)
		if verr != nil {
			return verr
		}
		total += n
		own++
		if len(plugintrust.SystemTrusted(e.Digest)) > 0 {
			still++
		}
		// By its digest when it carries no name — a record written by hand, or
		// by an rta older than names — so every approval counted is one the
		// answer names, as the single form names the digest it was given.
		label := e.Label()
		if label == "" {
			label = e.Short()
		}
		if !slices.Contains(names, label) {
			names = append(names, label)
		}
	}
	// Nothing of the operator's own to withdraw is the same answer with a
	// count of 0, not a sentence in its place: a Text view here meant a script
	// sweeping a fleet met pairs on one machine and prose on the next.
	them := format.Plural(own, "it", "them")
	what, next := strings.Join(names, ", "), format.Plural(own, "it will not load again", "none of them will load again")+
		"; a session already running keeps what it loaded — restart `rta mcp serve` or the TUI to be rid of "+them
	switch {
	case total == 0:
		opts.nothingToDo = true
		what, next = "nothing", "no approval of your own is recorded, so there was nothing to withdraw"
	case opts.dryRun && still > 0:
		next = "run without --dry-run to withdraw " + them + "; " +
			format.Plural(own, "it keeps loading, since the system root trusts it as well",
				"those the system root trusts as well would keep loading")
	case opts.dryRun:
		next = "run without --dry-run to withdraw " + them
	case still == 1 && own == 1:
		next = stillLoading
	case still == own:
		next = "they keep loading: the system root trusts them as well, so what is withdrawn is " +
			"your approvals and any location you allowed them"
	case still > 0:
		next = "those the system root trusts as well keep loading, without any location you allowed them; " +
			"the rest will not load again, and a session already running keeps what it loaded — " +
			"restart `rta mcp serve` or the TUI to be rid of them"
	}
	return renderView(cmd, opts, untrustAnswer(what, total, system+still, next, opts.dryRun))
}

// runPluginRemoveAll uninstalls every managed plugin, one at a time through
// the same path `remove <name>` takes, and reports what each one left behind.
//
// A failure part-way stops the sweep rather than carrying on: unlike an
// upgrade, where one unreachable index says nothing about the next plugin, a
// remove that fails means the store or the lockfile did not take a write, and
// the honest thing is to stop and say which plugin was being removed when it
// happened.
func runPluginRemoveAll(cmd *cobra.Command, opts *globalOpts) error {
	if !opts.dryRun && !opts.yes {
		proceed, err := confirmByPreview(cmd.Context(), cmd, opts, func() error { return runPluginRemoveAll(cmd, opts) })
		if err != nil {
			return err
		}
		if !proceed {
			return &view.Error{
				Code:    CodeConfirmRequired,
				Message: "uninstalling every managed plugin withdraws trust from every stored artifact and needs confirmation",
				Hint:    "re-run with --yes to confirm, or --dry-run to preview",
			}
		}
	}
	// Read as a removal reads it, so that a record which cannot be read is
	// refused rather than answered "no plugin is installed".
	locked, verr := plugindist.ReadLockForChange()
	if verr != nil {
		return verr
	}
	if len(locked) == 0 {
		opts.nothingToDo = true
		return renderView(cmd, opts, view.Text{Body: "no plugin is installed"})
	}
	remove := plugindist.Remove
	removedLabel := "removed"
	if opts.dryRun {
		remove = plugindist.PreviewRemove
		removedLabel = "would remove"
	}

	t := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Artifacts"},
		{Name: "Still Stated By"}}}
	orphaned := false
	still := 0
	for _, e := range locked {
		removed, verr := remove(e.Name)
		if verr != nil {
			return verr
		}
		still += systemTrustedAmong(removed.Digests)
		orphaned = orphaned || len(removed.Orphans) > 0
		t.Rows = append(t.Rows, []string{removed.Name, fmt.Sprint(len(removed.Digests)), strings.Join(removed.Orphans, ", ")})
	}

	body := fmt.Sprintf("%s %s — %s", removedLabel,
		format.Count(len(t.Rows), "plugin", "plugins"), removalNote(still, opts.dryRun))
	if still > 0 {
		body += ". Left alone: " + systemKeeps(still)
	}
	if orphaned {
		// Named rather than cleaned, the same as the single-name form: the
		// config file is the operator's, and `rta doctor` keeps reporting the
		// orphans until they decide.
		body += ". The config statements listed are yours to keep or delete"
	}
	return renderView(cmd, opts, view.Sections{Items: []view.Section{
		{ID: "removed", Title: "Removed", View: t},
		{ID: "summary", Title: "Summary", View: view.Text{Body: body}},
	}})
}

// completeAttachedIndexes offers the index names --index will actually match
// against: the ones attached right now, not the ones a manifest mentions.
func completeAttachedIndexes(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	indexes := plugindist.Indexes()
	out := make([]cobra.Completion, 0, len(indexes))
	for _, ix := range indexes {
		out = append(out, ix.Name)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
