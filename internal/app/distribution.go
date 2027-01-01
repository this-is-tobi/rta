package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/shellquote"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Distribution commands: install, upgrade, remove, search, and the
// index namespace. The design in one line — the index states claims, rta.lock
// records what rta computed — and the install output is a sequence of
// statements the operator can act on, ending with the two load-bearing lines:
// the pinned config heading and the credential variable, handed over at the
// one moment the operator has the digest in hand (a control that
// requires homework is a control that gets turned off).

// asWarnings puts what an index could not answer beside what the others did.
// A partial catalogue that renders like a whole one is the same failure
// Sections.Warnings was added for: nothing distinguishes "no index carries
// that plugin" from "the index carrying it could not be read".
// withOthers refuses with the first problem and says how many followed it.
//
// A count rather than a composite message: the individual problems each have
// their own message and their own hint, and `plugin index list` prints all of
// them, so the thing worth adding here is that there are more and where to see
// them. An operator who fixes one index and re-runs to discover the next is
// being handed the same answer in instalments.
//
// Counted as problems and not as indexes, because they are not the same
// number: a problem is a manifest or an index that could not be read, and one
// attached index holding a dozen manifests this rta is too old for is a dozen
// of them.
func withOthers(problems []*view.Error) *view.Error {
	verr := problems[0]
	if len(problems) == 1 {
		return verr
	}
	// The word alone after the number: format.Count carries its own count,
	// and the hint read "2 more attached 2 indexes".
	hint := fmt.Sprintf("%d more %s in the attached indexes — "+
		"`rta plugin index list` shows every one", len(problems)-1,
		format.Plural(len(problems)-1, "problem", "problems"))
	if verr.Hint != "" {
		hint = verr.Hint + ". " + hint
	}
	return verr.WithHint(hint)
}

func asWarnings(errs []*view.Error) []view.Error {
	out := make([]view.Error, 0, len(errs))
	for _, e := range errs {
		out = append(out, *e)
	}
	return out
}

func newPluginInstallCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "install <name | index/name>",
		Short: "Install a plugin from an attached index",
		Long: "Fetches the artifact an index claims, hashes it, launches it in the same\n" +
			"sandbox any load uses, and refuses if what it declares is not what the\n" +
			"index said — naming the index that made the claim. Only then does it\n" +
			"land: the managed store, the trust entry, and rta.lock, which records\n" +
			"what rta computed rather than what anybody claimed.\n\n" +
			"Installing is the trust decision: no separate `rta plugin trust` is\n" +
			"needed for a plugin installed this way.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeInstallable,
		RunE: func(cmd *cobra.Command, args []string) error {
			install := installPlugin
			if opts.dryRun {
				install = plugindist.PreviewInstall
			}
			answered := whileItWorks(cmd, opts, nil)
			rep, verr := install(cmd.Context(), args[0])
			answered()
			if verr != nil {
				return verr
			}
			return renderView(cmd, opts, installView(rep, opts.dryRun))
		},
	}
}

// installView renders the install sequence as a KeyValue page: what was
// claimed, what was fetched, what it hashed to, and what it declared.
func installView(rep plugindist.Report, dryRun bool) view.View {
	pin := rep.Name + "@" + registry.ShortDigest(rep.Digest)
	pairs := []view.Pair{
		{Key: "from", Value: rep.Index + " → " + rep.URL},
		{Key: "version", Value: rep.Version + " (the index's claim)"},
		{Key: "digest", Value: registry.ShortDigest(rep.Digest) + " (computed by rta from the bytes)"},
		{Key: "declares", Value: declaresLine(rep.Declared)},
	}
	pairs = append(pairs, refusedPairs(rep.Name, rep.Refused)...)
	// Named here and not only at `rta plugin search`, because this is the
	// moment it costs something to not know. The artifact is installed and
	// trusted, and a plugin whose need is ungranted runs and fails at the call
	// that wanted the file — so an operator who never sees this line meets it
	// later as somebody else's "operation not permitted".
	//
	// Install is deliberately not the place the grant happens. Letting an
	// artifact run and letting it read a credential location are separate
	// decisions, and this line is the first half of the second one.
	if len(rep.Declared.Needs) > 0 {
		asks := make([]string, len(rep.Declared.Needs))
		for i, n := range rep.Declared.Needs {
			asks[i] = needLine(n)
		}
		pairs = append(pairs, view.Pair{Key: "asks to read",
			Value: strings.Join(asks, ", ") + " — not granted by installing; " +
				"`rta plugin access add " + rep.Name + "` decides"})
	}
	// Looked up now, while the person who chose this plugin is reading:
	// a program missing here is otherwise met as the first call's failure.
	if len(rep.Declared.Runs) > 0 {
		line, missing := programsHere(rep.Declared, pluginConfig.For(rep.Name))
		if len(missing) > 0 {
			line += " — calls that start " + format.And(missing) + " fail until it is installed"
		}
		pairs = append(pairs, view.Pair{Key: "runs", Value: line})
	}
	installedLabel := "installed"
	// What to do next depends on what the plugin reads from a config. One that
	// reads nothing was told "to configure it" all the same, with a heading for
	// keys it does not have; the next step for it is to see how it is called.
	configureLabel := "to use it"
	configureNote := "`rta explain " + firstCapability(rep.Declared) + "` shows how to call it"
	if keyed := firstConfigured(rep.Declared); keyed != "" {
		// A sentence, not a YAML key with a dash after it: "plugins.pg@abc: — `rta
		// explain pg.query` lists its keys" read as a line of config that stopped.
		configureLabel = "to configure it"
		configureNote = "its keys go under `plugins." + pin + ":` in the config, or in a profile — `rta explain " +
			keyed + "` lists them"
	}
	// Said by the report that makes the decision, in the words of doctor's own
	// row for it. Installing is the trust decision (the install help says so),
	// and the report ended without a word about it while `rta plugin --help`
	// says a plugin runs once its artifact is approved with `rta plugin trust`:
	// nothing on the page said whether that was still owed, or that a binary had
	// just been approved to run.
	trustNote := "approved to run at digest " + registry.ShortDigest(rep.Digest) +
		" — installing is that decision, and `rta plugin untrust " + rep.Name + "` takes it back"
	if dryRun {
		installedLabel = "would install to"
		trustNote = "installing would approve it to run at digest " + registry.ShortDigest(rep.Digest) +
			" — `rta plugin untrust " + rep.Name + "` takes it back"
		// A step to take, not a condition: "once installed" over this sentence
		// read as the state of a plugin that was not.
		configureLabel = "to install it"
		configureNote = "run without --dry-run to fetch it and land it — nothing was written"
	}
	pairs = append(pairs, []view.Pair{
		{Key: installedLabel, Value: rep.Path},
		{Key: "trust", Value: trustNote},
		{Key: configureLabel, Value: configureNote},
	}...)
	if creds := credentialVars(rep.Declared); len(creds) > 0 {
		// Named, not spelled as a command. `export A, B` reads like a line to
		// paste and is not one — a shell takes the comma as part of the
		// identifier and refuses the whole thing — and a report that hands out
		// a broken command is worse than one that hands out none. Where rta
		// does write a real export line it writes one per variable with a
		// placeholder, which is the TUI's `y` (copyExportLine).
		pairs = append(pairs, view.Pair{Key: "credentials",
			Value: strings.Join(creds, ", ") +
				" — from the environment or a profile's `secrets:`, never the config file"})
		// Beside the variable, since the program is signed in already on most machines
		// this plugin is put on, and the variable alone has its reader make a token.
		if program, input := plugin.LoginProgram(rep.Name); program != "" &&
			slices.Contains(creds, "$"+plugin.LocalEnvVar(rep.Name, input)) {
			pairs = append(pairs, view.Pair{Key: "or a login",
				Value: "`rta login " + rep.Name + "` has your own calls act with the login " + program + " holds, and asks before it does"})
		}
	}
	return view.KeyValue{Pairs: pairs}
}

func declaresLine(p plugin.Plugin) string {
	ids := make([]string, 0, len(p.Capabilities))
	counts := map[plugin.Safety]int{}
	grants, personOnly := 0, 0
	takesProfile := false
	for _, c := range p.Capabilities {
		ids = append(ids, c.ID)
		counts[c.Safety]++
		// What the gate asks, not what the declaration marked: a write needs
		// a grant whether or not it says so, and a capability no agent ever
		// reaches needs none.
		if grant.Required(c, "") && !c.HumanOnly {
			grants++
		}
		// Counted apart rather than dropped. The search row that brought the
		// person here counts every capability that is not a read, because a
		// manifest cannot say which ones refuse an agent outright, and a line
		// that then read three where the row had read five looked like bytes
		// that differed from the claim this install checks. The two numbers
		// differ by exactly these.
		if grant.Required(c, "") && c.HumanOnly {
			personOnly++
		}
		takesProfile = takesProfile || (!c.HumanOnly && plugin.Profilable(c))
	}
	sort.Strings(ids)
	var classes []string
	if counts[plugin.Read] == len(p.Capabilities) {
		classes = append(classes, "all read")
	} else {
		for _, s := range plugin.Safeties() {
			if counts[s] > 0 {
				classes = append(classes, fmt.Sprintf("%d %s", counts[s], s))
			}
		}
	}
	classes = append(classes, grant.NeedLine(grants, takesProfile))
	if personOnly > 0 {
		classes = append(classes, format.Count(personOnly, "is", "are")+" for a person at a terminal")
	}
	return strings.Join(ids, ", ") + " — " + strings.Join(classes, " · ")
}

// firstConfigured is the first of the plugin's capabilities, by ID, with an input
// that has a key in the config to be read from, "" when none has: what makes "its
// keys go under plugins.<name>" true, and whose page lists some.
func firstConfigured(p plugin.Plugin) string {
	first := ""
	for _, c := range p.Capabilities {
		if (first == "" || c.ID < first) &&
			slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Config != "" }) {
			first = c.ID
		}
	}
	return first
}

func firstCapability(p plugin.Plugin) string {
	if len(p.Capabilities) == 0 {
		return p.Name
	}
	ids := make([]string, 0, len(p.Capabilities))
	for _, c := range p.Capabilities {
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)
	return ids[0]
}

// credentialVars lists the environment variables the plugin's credential
// inputs read, deduped and sorted — the same Local+EnvFallback gate `rta
// explain` applies, for its reason: a variable printed here that
// nothing reads is documentation of a channel that does not exist.
func credentialVars(p plugin.Plugin) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range p.Capabilities {
		for _, f := range c.Inputs {
			if !f.Local || !f.EnvFallback || !f.Type.Sensitive() {
				continue
			}
			name := "$" + plugin.LocalEnvVar(c.ID, f.Name)
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

func newPluginRemoveCommand(opts *globalOpts) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "rm <name> | --all",
		Short: "Uninstall a managed plugin",
		Long: "Removes the store entry, the bin/ link, your trust in every stored\n" +
			"digest, and the rta.lock record — and names the config statements that\n" +
			"now point at nothing, without touching them: the config file is yours,\n" +
			"and `rta doctor` keeps reporting the orphans until you decide.\n\n" +
			"`--all` does that for every managed plugin.",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeManaged,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, verr := bulkScope(cmd, args, all, "plugin.remove.scope", "remove", "pg")
			if verr != nil {
				return verr
			}
			if all {
				return runPluginRemoveAll(cmd, opts)
			}
			if !opts.dryRun && !opts.yes {
				// The refusal for a name nothing manages comes before the
				// ask: a confirmation claiming trust would be withdrawn from
				// stored artifacts, for a name that has none, made a typo
				// read as a decision and sent the operator to re-run with
				// --yes only to be told it was never installed.
				if _, verr := plugindist.PreviewRemove(name); verr != nil {
					return verr
				}
				proceed, err := confirmByPreview(cmd.Context(), cmd, opts, func() error { return cmd.RunE(cmd, args) })
				if err != nil {
					return err
				}
				if !proceed {
					return &view.Error{
						Code:    CodeConfirmRequired,
						Message: "removing " + name + " withdraws trust from every stored artifact and needs confirmation",
						Hint:    "re-run with --yes to confirm, or --dry-run to preview",
					}
				}
			}
			remove := plugindist.Remove
			if opts.dryRun {
				remove = plugindist.PreviewRemove
			}
			removed, verr := remove(name)
			if verr != nil {
				return verr
			}
			still := systemTrustedAmong(removed.Digests)
			removedLabel, artifactsNote := "removed", removalNote(still, opts.dryRun)
			if opts.dryRun {
				removedLabel = "would remove"
			}
			pairs := []view.Pair{
				{Key: removedLabel, Value: removed.Name},
				{Key: "artifacts", Value: fmt.Sprintf("%d (%s)", len(removed.Digests), artifactsNote)},
			}
			if still > 0 {
				pairs = append(pairs, view.Pair{Key: "left alone", Value: systemKeeps(still)})
			}
			if len(removed.Orphans) > 0 {
				pairs = append(pairs, view.Pair{Key: "still states it",
					Value: strings.Join(removed.Orphans, ", ") + " — yours to keep or delete"})
			}
			return renderView(cmd, opts, view.KeyValue{Pairs: pairs})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "uninstall every managed plugin")
	return cmd
}

// removalNote says what a remove did to the trust in the artifacts it took
// out of the store, still being how many of them the system root trusts as
// well.
//
// "Trust withdrawn from each" was said of every one, and for a digest the
// system root trusts it is false: the store's copy goes and the operator's
// approval with it, while the image's or the package's trust stays, and a
// copy of that artifact anywhere else goes on loading. Where there is one,
// what went is named as the operator's approval, the words untrust uses of
// the same case, and the answer says what was left alone.
func removalNote(still int, dryRun bool) string {
	what := "trust"
	if still > 0 {
		what = "your approval"
	}
	if dryRun {
		return what + " would be withdrawn from each"
	}
	return what + " withdrawn from each"
}

func newPluginPruneCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "prune",
		Short: "Drop the stored versions no plugin runs",
		Long: "An upgrade keeps the artifact it replaces in the store, with your approval\n" +
			"of it, so an index that moves back to it lands on bytes already approved,\n" +
			"and removes the ones from before that. This removes the one it kept too:\n" +
			"every stored version that is neither the one bin/ points at nor the one\n" +
			"rta.lock records, withdrawing trust from each the way remove does. One\n" +
			"that an open rta still runs stays until that rta is closed. A plugin whose\n" +
			"store names no current version is left alone, and the row says so. A version\n" +
			"that cannot be removed does not keep the others: a warning names its plugin,\n" +
			"and the command ends with an error.\n\n" +
			"A plugin found on $PATH runs from a private copy. The copies nobody has\n" +
			"started in a day go too, and your approval of the plugin stays.",
		Example: "  rta plugin prune --dry-run\n" +
			"  rta plugin prune --yes",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !opts.dryRun && !opts.yes {
				proceed, err := confirmByPreview(cmd.Context(), cmd, opts, func() error { return cmd.RunE(cmd, args) })
				if err != nil {
					return err
				}
				if !proceed {
					return &view.Error{
						Code:    CodeConfirmRequired,
						Message: "pruning withdraws trust from every stored artifact it removes and needs confirmation",
						Hint:    "re-run with --yes to confirm, or --dry-run to preview",
					}
				}
			}
			prune := plugindist.Prune
			if opts.dryRun {
				prune = plugindist.PreviewPrune
			}
			pruned, verr := prune()
			if verr != nil && len(pruned) == 0 {
				return verr
			}
			copies, copied := plugindist.PruneCopies(opts.dryRun)
			v, some := pruneView(pruned, copies, copied, opts.dryRun)
			opts.nothingToDo = !some
			if err := renderView(cmd, opts, v); err != nil {
				return err
			}
			// Shown first, then refused, as a sweep's page is (upgradeAllView):
			// approvals went with what is on it.
			if verr == nil {
				verr = pruneIncomplete(pruned)
			}
			if verr != nil {
				return verr
			}
			return nil
		},
	}
}

// pruneView is the page of a prune, and whether it removes anything: a page that
// only says what stays has no question to ask.
func pruneView(pruned []plugindist.Pruned, copies int, copied int64, dryRun bool) (v view.View, some bool) {
	if len(pruned) == 0 && copies == 0 {
		return view.Text{Body: "nothing to prune — every stored version is the one its plugin runs"}, false
	}
	freed := "Freed"
	if dryRun {
		freed = "Would free"
	}
	t := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Kept"}, {Name: "Removed"}, {Name: freed}}}
	var total int64
	for _, p := range pruned {
		if p.Unclear {
			t.Rows = append(t.Rows, []string{p.Name, shortAll(p.Kept), "none: nothing says which version is current", ""})
			continue
		}
		kept, removed := shortAll(p.Kept), shortAll(p.Removed)
		if len(p.InUse) > 0 {
			kept += ", and until the rta that runs " + format.Plural(len(p.InUse), "it", "them") + " is closed " + shortAll(p.InUse)
		}
		if removed == "" {
			removed = "none"
		}
		some = some || len(p.Removed) > 0
		total += p.Bytes
		t.Rows = append(t.Rows, []string{p.Name, kept, removed, format.Bytes(p.Bytes)})
	}
	if copies > 0 {
		some = true
		total += copied
		t.Rows = append(t.Rows, []string{"found on $PATH", "", format.Count(copies, "private copy", "private copies"), format.Bytes(copied)})
	}
	t.Rows = append(t.Rows, []string{"total", "", "", format.Bytes(total)})
	var warnings []view.Error
	for _, p := range pruned {
		if p.Problem != nil {
			warnings = append(warnings, *notAllRemoved(p.Name, p.Problem).WithHint("`rta plugin prune` takes the rest once that is put right"))
		}
	}
	if len(warnings) > 0 {
		return view.Sections{Items: []view.Section{{ID: "pruned", Title: "Pruned", View: t}}, Warnings: warnings}, some
	}
	return t, some
}

// notAllRemoved is the line about old builds of a plugin that stayed on the disk,
// with what kept them there.
func notAllRemoved(name string, p *view.Error) *view.Error {
	return view.Errorf(p.Code, "the old builds of %s were not all removed: %s", name, p.Message)
}

// pruneIncomplete is the refusal a prune ends with where a build could not go, so
// that a script does not take it for one that finished.
func pruneIncomplete(pruned []plugindist.Pruned) *view.Error {
	var names []string
	for _, p := range pruned {
		if p.Problem != nil {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return view.Errorf("plugin.prune.incomplete", "not every old build of %s was removed", format.And(names)).
		WithHint("the others are pruned; the warnings above say what stopped these")
}

// clearedPairs says which older builds an upgrade took out of the store, and
// which it could not: the approvals went with them, and that is never done
// without a word.
func clearedPairs(up plugindist.Upgraded, dryRun bool) []view.Pair {
	const key = "old builds"
	c := up.Cleared
	var pairs []view.Pair
	if n := len(c.Removed); n > 0 {
		verb := "removed"
		if dryRun {
			verb = "would remove"
		}
		pairs = append(pairs, view.Pair{Key: key, Value: fmt.Sprintf("%s the %s from before %s%s, %s",
			verb, format.Plural(n, "one", strconv.Itoa(n)), registry.ShortDigest(up.FromDigest),
			approvalsGone(n, len(c.Approved)), format.Bytes(c.Bytes))})
	}
	if n := len(c.InUse); n > 0 {
		pairs = append(pairs, view.Pair{Key: key, Value: shortAll(c.InUse) + " " + format.Plural(n, "stays", "stay") +
			" while an open rta runs " + format.Plural(n, "it", "them") + "; `rta plugin prune` removes " +
			format.Plural(n, "it", "them") + " once that is closed"})
	}
	if c.Problem != nil {
		pairs = append(pairs, view.Pair{Key: key, Value: "not all removed: " + c.Problem.Message +
			" — `rta plugin prune` removes the rest"})
	}
	return pairs
}

// approvalsGone is what a receipt that removed builds says of their approvals,
// where approved of them stay, being for the same bytes outside the store too.
func approvalsGone(removed, approved int) string {
	switch gone := removed - approved; {
	case gone == 0:
		return ""
	case approved == 0:
		return " and your approval of " + format.Plural(removed, "it", "each")
	default:
		return fmt.Sprintf(" and your approval of %d of them", gone)
	}
}

// shortAll spells a list of digests the way a person quotes them.
func shortAll(digests []string) string {
	out := make([]string, 0, len(digests))
	for _, d := range digests {
		out = append(out, registry.ShortDigest(d))
	}
	return strings.Join(out, ", ")
}

// stalePinPairs says what an upgrade does to the config that pinned the old
// build: which profiles and which `plugins:` section name it, and the command
// that moves the profiles. Nothing when nothing does.
//
// It said "your pin plugins.pg@abc no longer applies; the new pin is pg@def" on
// every upgrade, whether or not the config named the old build at all, and
// never named `rta profile repin`, which rewrites every profile entry in one
// command. The first made a person with no pin look for one; the second left
// the one with forty profile entries to find the command in the docs after
// each of them refused at its next --profile.
func stalePinPairs(name, from, to string, dryRun bool, move string) []view.Pair {
	profiles, section, agreed := pinnedTo(name, from)
	newPin := name + "@" + registry.ShortDigest(to)
	var pairs []view.Pair
	if n := len(profiles); n > 0 {
		them := format.Plural(n, "it", "them")
		note := format.Count(n, "profile", "profiles") + " (" + strings.Join(profiles, ", ") + ") " +
			format.Plural(n, "pins", "pin") + " " + name + "@" + registry.ShortDigest(from)
		if dryRun {
			note += ", and will refuse after the " + move + " until `rta profile repin --all --plugin " + name +
				"` points " + them + " at " + newPin
		} else {
			note += " and now " + format.Plural(n, "refuses", "refuse") + " — `rta profile repin --all --plugin " +
				name + "` points " + them + " at " + newPin
		}
		pairs = append(pairs, view.Pair{Key: "your profiles", Value: note})
	}
	if section {
		// Said as what it does to the next call, since that is refused now
		// rather than run without the section (pluginconf.Resolver.Withheld), and
		// with the one command that moves it, as the profiles' line above names
		// theirs.
		pin := "plugins." + name + "@" + registry.ShortDigest(from)
		repin := "`rta config repin --plugin " + name + "` points it at " + newPin
		note := pin + " no longer applies, and " + name + "'s calls are refused until " + repin
		if dryRun {
			note = pin + " still applies — after the " + move + " " + name + "'s calls are refused until " + repin
		}
		pairs = append(pairs, view.Pair{Key: "your pin", Value: note})
	}
	if len(agreed) > 0 {
		pin := "logins." + name + "@" + registry.ShortDigest(from)
		calls := "your calls to " + strings.Join(agreed, ", ")
		repin := "`rta config repin --plugin " + name + "` points it at " + newPin
		note := pin + " no longer applies, and " + calls + " are refused until " + repin
		if dryRun {
			note = pin + " still applies — after the " + move + " " + calls + " are refused until " + repin
		}
		pairs = append(pairs, view.Pair{Key: "your login", Value: note})
	}
	return pairs
}

// pinnedTo is which profiles, sorted, and whether the plugins: section pin the
// build with this digest, and the servers a line of logins: that pins it agrees to.
// Nothing when the config does not read.
func pinnedTo(name, digest string) (profiles []string, section bool, agreed []string) {
	cfg, err := config.Load()
	if err != nil {
		return nil, false, nil
	}
	pins := func(key string) bool {
		ns, _, pin := config.SplitKey(key)
		return ns == name && pin != "" && strings.HasPrefix(digest, pin)
	}
	for pname, p := range cfg.Profiles {
		for key := range p.Plugins {
			if pins(key) {
				profiles = append(profiles, pname)
				break
			}
		}
	}
	sort.Strings(profiles)
	for key := range cfg.Plugins {
		section = section || pins(key)
	}
	for key, servers := range cfg.Logins {
		if pins(key) {
			agreed = append(agreed, servers...)
		}
	}
	sort.Strings(agreed)
	return profiles, section, agreed
}

// regainedPairs says what applies again when a move lands on a build that ran
// here before: what it was given to read, the grants issued against it that
// are still inside their window, and the profiles and the plugins: section
// that pin it. Nothing when nothing does, which is every build that never ran
// here.
//
// **Because each is bound to the digest, and a move back lands on one.** Trust,
// access and grants name the bytes they were decided about (plugintrust,
// grant.Grant's Digest), and a build moved off keeps them, so an index that
// moves a plugin back to a build that was given the kubeconfig hands it the
// kubeconfig again, and a grant issued against it that has not run out
// authorizes again — all without a word, while the receipt said only what the
// build moved off left behind. Each line names the command that takes it back.
func regainedPairs(up plugindist.Upgraded, dryRun bool) []view.Pair {
	if up.Digest == "" || up.Digest == up.FromDigest {
		return nil
	}
	to := up.Name + "@" + registry.ShortDigest(up.Digest)
	will := func(now, later string) string {
		if dryRun {
			return later
		}
		return now
	}
	var pairs []view.Pair
	trust := plugintrust.Load()
	if given := trust.Allowed(up.Digest); len(given) > 0 {
		lines := make([]string, len(given))
		for i, n := range given {
			lines[i] = needLine(plugin.Need(n))
		}
		pairs = append(pairs, view.Pair{Key: "your access", Value: to + " was given " + strings.Join(lines, ", ") +
			" when it ran here before, and " + will("has it again", "will have it again") +
			" — `rta plugin access rm " + up.Name + " " + strings.Join(given, " ") + "` takes it back"})
	}
	if paths := trust.Paths(up.Digest); len(paths) > 0 {
		command := "rta plugin access rm " + up.Name
		for _, p := range paths {
			command += " --path " + shellquote.Arg(p)
		}
		pairs = append(pairs, view.Pair{Key: "your paths", Value: to + " was given " + strings.Join(paths, ", ") +
			" under confine: strict when it ran here before, and " + will("has them again", "will have them again") +
			" — `" + command + "` takes them back"})
	}
	if grants, verr := grant.Load(); verr == nil {
		now := time.Now()
		var named []string
		n := 0
		for _, g := range grants {
			if grant.Namespace(g.Target) != up.Name || g.Digest != up.Digest || !g.Active(now) {
				continue
			}
			n++
			if !slices.Contains(named, g.Named()) {
				named = append(named, g.Named())
			}
		}
		if n > 0 {
			pairs = append(pairs, view.Pair{Key: "your grants", Value: format.Count(n, "grant", "grants") +
				" issued against " + to + " " + will(format.Plural(n, "authorizes", "authorize")+" again",
				"will authorize again") + ": " + strings.Join(named, ", ") + " — `rta grant revoke " + up.Name +
				"` takes back every grant on " + up.Name})
		}
	}
	if profiles, section, agreed := pinnedTo(up.Name, up.Digest); len(profiles) > 0 || section || len(agreed) > 0 {
		if n := len(profiles); n > 0 {
			pairs = append(pairs, view.Pair{Key: "your profiles", Value: format.Count(n, "profile", "profiles") +
				" (" + strings.Join(profiles, ", ") + ") " + format.Plural(n, "pins", "pin") + " " + to + " and " +
				will(format.Plural(n, "applies", "apply")+" again", "will apply again")})
		}
		if section {
			pairs = append(pairs, view.Pair{Key: "your pin", Value: "plugins." + to + " " +
				will("applies again", "will apply again")})
		}
		if len(agreed) > 0 {
			program, _ := plugin.LoginProgram(up.Name)
			pairs = append(pairs, view.Pair{Key: "your login", Value: "logins." + to + " " +
				will("applies again", "will apply again") + ": your calls to " + strings.Join(agreed, ", ") + " " +
				will("act", "will act") + " with " + program + "'s login"})
		}
	}
	return pairs
}

// leftBehind is everything an upgrade leaves bound to the build it replaced,
// each said with the command that binds it to the new one: the profiles and
// the plugins: section pinned to it (stalePinPairs), what the operator let it
// read, and the grants issued against it; and what names a capability that build
// had and the new one has not (droppedPairs). Nothing when nothing is.
//
// Said, and never done. Each is a decision somebody made about the old bytes —
// that a profile's credentials go to them, that they may read the kubeconfig,
// that an agent may call them — and the new build is another artifact, which
// upgrading approves to run and to nothing more. Only the profiles and the
// section were said, so a kube whose kubeconfig was given to the old build met
// its next call with kubectl's "operation not permitted", over a file it had
// read before the upgrade, and nothing on the receipt said why.
func leftBehind(up plugindist.Upgraded, dryRun bool) []view.Pair {
	move := "upgrade"
	if up.Older {
		move = "downgrade"
	}
	pairs := stalePinPairs(up.Name, up.FromDigest, up.Digest, dryRun, move)
	pairs = append(pairs, unreadKeyPairs(up, dryRun)...)
	pairs = append(pairs, droppedPairs(up, dryRun, move)...)
	pairs = append(pairs, lostAccessPairs(up, dryRun, move)...)
	return append(pairs, replacedGrantPairs(up, dryRun, move)...)
}

// lostAccessPairs says what the operator let the old build read that the new
// one may not: the credential locations it was given and still declares, and
// the paths named for it under confine: strict. Both are recorded against the
// artifact's digest (plugintrust), so a new build starts with neither unless
// these same bytes were given them before.
//
// The command names the locations whenever they are fewer than the build
// declares. `rta plugin access add kube` alone gives everything it asks for,
// and the line would then be handing out, in the operator's name, a location
// the old build was never given. A location the new build no longer declares
// is left out too: giving it opens nothing.
func lostAccessPairs(up plugindist.Upgraded, dryRun bool, move string) []view.Pair {
	trust := plugintrust.Load()
	had, has := trust.Allowed(up.FromDigest), trust.Allowed(up.Digest)
	var lost []plugin.Need
	for _, n := range up.Declared.Needs {
		if slices.Contains(had, string(n)) && !slices.Contains(has, string(n)) {
			lost = append(lost, n)
		}
	}
	named := trust.Paths(up.Digest)
	var paths []string
	for _, p := range trust.Paths(up.FromDigest) {
		if !slices.Contains(named, p) {
			paths = append(paths, p)
		}
	}
	from, to := up.Name+"@"+registry.ShortDigest(up.FromDigest), up.Name+"@"+registry.ShortDigest(up.Digest)
	said := func(what, command string) string {
		if dryRun {
			return from + " can read " + what + ", and after the " + move + " " + to + " cannot until `" + command + "`"
		}
		return from + " could read " + what + ", and " + to + " cannot until `" + command + "`"
	}
	var pairs []view.Pair
	if len(lost) > 0 {
		command := "rta plugin access add " + up.Name
		lines := make([]string, len(lost))
		for i, n := range lost {
			lines[i] = needLine(n)
			if len(lost) < len(up.Declared.Needs) {
				command += " " + string(n)
			}
		}
		pairs = append(pairs, view.Pair{Key: "your access", Value: said(strings.Join(lines, ", "), command)})
	}
	if len(paths) > 0 {
		command := "rta plugin access add " + up.Name
		for _, p := range paths {
			command += " --path " + shellquote.Arg(p)
		}
		pairs = append(pairs, view.Pair{Key: "your paths",
			Value: said(strings.Join(paths, ", ")+" under confine: strict", command)})
	}
	return pairs
}

// replacedGrantPairs names the grants issued against the old build. A grant is
// bound to the build it was issued against (grant.Grant's Digest), so once
// another answers for the plugin, each one standing on it is listed, inside
// its window, and authorizes nothing: the calls it was issued for are refused
// in the words an ungranted call gets. `rta grant list` marks them and rta
// doctor warns of them; this is where they became so.
//
// But for a server that is open and started with the old build, which goes on
// honouring them. Those are said apart, with the server: the upgrade may be the
// one that fixes what the old build does wrong.
//
// The ones on what this rta refuses of the new build are a line of their own.
// `rta grant allow` answers for them with the refusal, so naming it there sends the
// operator to a command that cannot do what the line says. So are the ones on what the new
// build does not have at all (droppedBy).
func replacedGrantPairs(up plugindist.Upgraded, dryRun bool, move string) []view.Pair {
	grants, verr := grant.Load()
	if verr != nil {
		return nil
	}
	from, to := up.Name+"@"+registry.ShortDigest(up.FromDigest), up.Name+"@"+registry.ShortDigest(up.Digest)
	dropped := droppedBy(up)
	var again, waits, over []grant.Grant
	for _, g := range grants {
		if grant.Namespace(g.Target) != up.Name || g.Digest != up.FromDigest {
			continue
		}
		switch {
		case slices.ContainsFunc(up.Refused, func(f registry.Refused) bool { return f.Capability.ID == g.Target }):
			waits = append(waits, g)
		case slices.Contains(dropped, g.Target):
			over = append(over, g)
		default:
			again = append(again, g)
		}
	}
	var pairs []view.Pair
	open, _ := agentsession.List()
	line := func(grants []grant.Grant, now, then, fix string) {
		n := len(grants)
		if n == 0 {
			return
		}
		note := format.Count(n, "grant", "grants") + " issued against " + from + " " + now + ": "
		if dryRun {
			note = format.Count(n, "grant", "grants") + " issued against " + from + " will " + then + ": "
		}
		var named []string
		for _, g := range grants {
			if !slices.Contains(named, g.Named()) {
				named = append(named, g.Named())
			}
		}
		pairs = append(pairs, view.Pair{Key: "your grants", Value: note + strings.Join(named, ", ") + " — " + fix})
	}
	say := func(grants []grant.Grant, fix string) {
		honoured := slices.DeleteFunc(slices.Clone(grants), func(g grant.Grant) bool { return len(rtagrant.HonouredStill(open, g)) == 0 })
		dead := slices.DeleteFunc(slices.Clone(grants), func(g grant.Grant) bool { return len(rtagrant.HonouredStill(open, g)) > 0 })
		const where = " in a server that started with that build"
		line(honoured, "still "+format.Plural(len(honoured), "lets", "let")+" calls through"+where, "still let calls through after the "+move+where,
			"reconnect the client to end that: "+strings.Join(rtagrant.HonouredStill(open, honoured...), ", ")+"; then "+fix)
		line(dead, format.Plural(len(dead), "authorizes", "authorize")+" nothing now", "authorize nothing after the "+move, fix)
	}
	say(again, "`rta grant allow` issues "+format.Plural(len(again), "it", "each")+" again for "+to)
	say(waits, grant.RefusedFix(len(waits)))
	say(over, to+" does not have "+format.Plural(len(over), "it", "them")+", so there is none to issue again")
	return pairs
}

// completeInstallable offers the names the attached indexes claim and that are
// not installed yet. `rta plugin install <TAB>` fell back to the files of the
// current directory, an answer to a question nobody asked: the names are in
// manifests already on the disk, and reading them fetches nothing.
func completeInstallable(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	installed := map[string]bool{}
	for _, e := range plugindist.ReadLock() {
		installed[e.Name] = true
	}
	seen := map[string]bool{}
	var out []cobra.Completion
	for _, ix := range plugindist.Indexes() {
		listed, _ := plugindist.Manifests(ix)
		for _, l := range listed {
			name := l.Manifest.Name
			if installed[name] || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, cobra.CompletionWithDesc(name, l.Manifest.Summary+" — "+ix.Name))
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeManaged offers the plugins rta installed, which is what upgrade and
// remove act on, described by the version and index each came from.
func completeManaged(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for _, e := range plugindist.ReadLock() {
		out = append(out, cobra.CompletionWithDesc(e.Name, e.Version+" from "+e.Index))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeIndexes offers the attached indexes.
func completeIndexes(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for _, ix := range plugindist.Indexes() {
		out = append(out, ix.Name)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// upToDateValue is the answer to an upgrade that found nothing newer. It is
// the index as last updated that was read: an upgrade fetches the artifact the
// index claims and never the index itself, so "up to date" beside an index
// that has since moved on read as a verdict on the repository, and the person
// whose maintainer had just tagged a release had no way to learn that
// `rta plugin index update` was the step left.
func upToDateValue(up plugindist.Upgraded) string {
	return up.Name + " " + up.Version + " (" + registry.ShortDigest(up.FromDigest) + ") by its index " + asLastUpdated
}

// asLastUpdated ends every answer that nothing is newer: which copy of an index
// was read, and the command that reads a newer one.
const asLastUpdated = "as last updated — `rta plugin index update` fetches newer claims"

// nothingOutdated is the answer of `plugin outdated` with nothing to list, about
// one index or, with none named, about them all.
func nothingOutdated(index string) string {
	if index != "" {
		return "every plugin installed from " + index + " matches what it claims " + asLastUpdated
	}
	return "every installed plugin matches what its index claims " + asLastUpdated
}

// The moves `rta plugin install`, `rta plugin upgrade <name>` and `rta plugin index` make,
// variables so a test can stand in for the index and the artifact.
var (
	installPlugin          = plugindist.Install
	attachIndex            = plugindist.AddIndexAt
	updateIndexes          = plugindist.UpdateIndex
	upgradePlugin          = plugindist.Upgrade
	previewUpgradePlugin   = plugindist.PreviewUpgrade
	downgradePlugin        = plugindist.Downgrade
	previewDowngradePlugin = plugindist.PreviewDowngrade
)

// The sweeps `rta plugin upgrade --all` makes, variables for the same reason.
var (
	upgradeEveryPlugin        = plugindist.UpgradeAll
	previewUpgradeEveryPlugin = plugindist.PreviewUpgradeAll
)

// upgradeNamed is `rta plugin upgrade <name>`: the move, and first, for an
// index that now claims an older version than the one installed, the question.
//
// **An older claim is asked about, never taken unasked.** An upgrade used to
// take it and say "upgraded pg 1.4.0 → 1.3.2", so a maintainer's revert, or an
// index pointed back at a genuine release with a known hole in it, moved every
// machine that ran `index update && upgrade` with nothing to stop on. Here a
// person at a terminal is shown both versions and asked; --yes answers for a
// script, and with nobody to ask it is refused as any unconfirmed change is,
// before anything is fetched. --dry-run previews the move without asking. The
// yes is to the version shown (plugindist.Downgrade).
//
// The versions are the index's claims: this notices an index that moves a
// plugin back while telling the truth about it, and never trusts anything
// because of a version (plugindist.compareClaims).
func upgradeNamed(cmd *cobra.Command, opts *globalOpts, name string) (plugindist.Upgraded, error) {
	ctx := cmd.Context()
	upgrade, downgrade := upgradePlugin, downgradePlugin
	if opts.dryRun {
		upgrade, downgrade = previewUpgradePlugin, previewDowngradePlugin
	}
	up, verr := upgrade(ctx, name)
	if verr != nil && verr.Code == plugindist.CodeDowngrade && up.Older {
		if !opts.dryRun && !opts.yes {
			if !confirmTerminal() {
				return up, &view.Error{Code: CodeConfirmRequired,
					Message: verr.Message + ", and moving it back needs confirmation",
					Hint:    "re-run with --yes to confirm, or --dry-run to preview"}
			}
			w := cmd.ErrOrStderr()
			waitline.Yield()
			fmt.Fprintln(w, onRows(fmt.Sprintf("%s %s is installed, and index %s now claims %s — an older version.",
				name, up.FromVersion, up.Index, up.Version)))
			if !askYes(ctx, w, "Move "+name+" back to "+up.Version+"? [y/N] ") {
				return up, declinedConfirmation(w)
			}
		}
		up, verr = downgrade(ctx, name, up.Version)
	}
	if verr != nil {
		return up, verr
	}
	return up, nil
}

// upgradeAnswer is the receipt of one plugin's move: what moved, the
// declaration diff, and what stays bound to the build it replaced.
func upgradeAnswer(up plugindist.Upgraded, dryRun bool) view.KeyValue {
	if up.UpToDate {
		return view.KeyValue{Pairs: []view.Pair{{Key: "up to date", Value: upToDateValue(up)}}}
	}
	label := "upgraded"
	switch {
	case up.Older && dryRun:
		label = "would downgrade"
	case up.Older:
		label = "downgraded"
	case dryRun:
		label = "would upgrade"
	}
	pairs := []view.Pair{
		{Key: label, Value: fmt.Sprintf("%s %s → %s", up.Name, up.FromVersion, up.Version)},
		{Key: "digest", Value: registry.ShortDigest(up.FromDigest) + " → " + registry.ShortDigest(up.Digest)},
	}
	if len(up.Diff) == 0 {
		pairs = append(pairs, view.Pair{Key: "declaration", Value: "unchanged"})
	}
	for _, line := range up.Diff {
		pairs = append(pairs, view.Pair{Key: "declaration", Value: line})
	}
	pairs = append(pairs, refusedPairs(up.Name, up.Refused)...)
	pairs = append(pairs, leftBehind(up, dryRun)...)
	pairs = append(pairs, regainedPairs(up, dryRun)...)
	pairs = append(pairs, clearedPairs(up, dryRun)...)
	if up.Older && dryRun {
		pairs = append(pairs, view.Pair{Key: "to move it back",
			Value: "run it without --dry-run and answer yes, or pass --yes — an older version is never taken unasked"})
	}
	return view.KeyValue{Pairs: pairs}
}

func newPluginUpgradeCommand(opts *globalOpts) *cobra.Command {
	var (
		all   bool
		index string
	)
	cmd := &cobra.Command{
		Use:   "upgrade <name> | --all",
		Short: "Move a managed plugin to what its index now claims",
		Long: "Re-verifies exactly like an install, then prints the declaration diff —\n" +
			"a capability changing safety class, or a destructive one appearing, is\n" +
			"the supply-chain event that matters, and precisely what a signature\n" +
			"does not tell you: the same publisher signing a worse plugin verifies\n" +
			"perfectly. The artifact it replaces stays in the store with your approval\n" +
			"of it, so an index that moves back to it lands on bytes already\n" +
			"approved, fetched again. The ones from before that are removed with your\n" +
			"approval of each, except one that an open rta still runs.\n\n" +
			"What \"now\" claims is the index as `rta plugin index update` last left it:\n" +
			"an upgrade never fetches the index itself.\n\n" +
			"An index that now claims an older version than the one installed is not\n" +
			"followed unasked: the upgrade stops before fetching anything, says which\n" +
			"two versions, and asks at a terminal — --yes answers. The versions are\n" +
			"the index's claims, read by their first three numbers: this catches an\n" +
			"index rolled back honestly, and one that lies about a version is not\n" +
			"stopped by it.\n\n" +
			"`--all` sweeps every installed plugin, and holds back any whose new\n" +
			"declaration would hand it more than you last approved — nobody reads a\n" +
			"diff going past in a sweep, so the diff stops the sweep instead — and\n" +
			"any its index would move back, --yes or not. Name the plugin to move it\n" +
			"anyway once you have read what changed.\n\n" +
			"The receipt names what the upgrade left bound to the build it replaced —\n" +
			"profile entries and a plugins: section pinned to it, what you let it\n" +
			"read, grants issued against it — each with the command that moves it,\n" +
			"and a sweep's names them under its table. None of it moves on its own:\n" +
			"each was a decision about the old bytes.",
		Example: "  rta plugin upgrade pg\n" +
			"  rta plugin upgrade --all --dry-run\n" +
			"  rta plugin upgrade --all --index official",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeManaged,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, verr := bulkScope(cmd, args, all, "plugin.upgrade.scope", "upgrade", "pg")
			if verr != nil {
				return verr
			}
			if index != "" && !all {
				return view.Errorf("plugin.upgrade.scope",
					"--index narrows a sweep, and this command names one plugin").
					WithHint("rta.lock already records which index " + name + " came from; " +
						"`rta plugin upgrade --all --index " + index + "` is the sweep")
			}
			if all {
				return runPluginUpgradeAll(cmd, opts, index)
			}
			answered := whileItWorks(cmd, opts, nil)
			up, err := upgradeNamed(cmd, opts, name)
			answered()
			if err != nil {
				return err
			}
			return renderView(cmd, opts, upgradeAnswer(up, opts.dryRun))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false,
		"upgrade every installed plugin, holding back any that would gain authority")
	cmd.Flags().StringVar(&index, "index", "",
		"with --all, sweep only the plugins installed from this index")
	completeFlag(cmd, "index", completeAttachedIndexes)
	return cmd
}

func newPluginSearchCommand(opts *globalOpts) *cobra.Command {
	var safety string
	cmd := &cobra.Command{
		Use:         "search [term]",
		Annotations: readOnly(),
		Short:       "List what the attached indexes claim to offer",
		Long: "Answers from the manifests alone — nothing is fetched or executed. Every\n" +
			"row is a claim, labelled with the index making it; install is where\n" +
			"claims meet evidence.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if safety != "" && !plugin.ValidSafety(safety) {
				return view.Errorf("plugin.search.safety",
					"%q is not a safety class", safety).
					WithHint("the classes are read, write, destructive")
			}
			term := ""
			if len(args) == 1 {
				term = args[0]
			}
			rows, problems := plugindist.Search(term, safety)
			if len(rows) == 0 {
				if len(plugindist.Indexes()) == 0 {
					return plugindist.NoIndexAttached()
				}
				// "nothing matches" is a claim about the catalogue, and it is
				// only true when there was a catalogue to search. With every
				// attached index unreadable there is nothing to match against,
				// and saying so names something the operator can fix instead
				// of something they would go on retyping.
				//
				// The first problem carries the refusal, and the hint says how
				// many more there are rather than pretending it was the only
				// one — fixing an index and re-running to be told about the
				// next is the same answer paid for twice. Not a composite
				// error: `plugin index list` already prints every one of them
				// with its own message, so the useful thing to hand over is
				// the command that does, and the exit code stays 1 however
				// many indexes are broken.
				if len(problems) > 0 {
					return withOthers(problems)
				}
			}
			// The table even when nothing matches, and the sentence beside it
			// for a screen: see view.Table.Empty.
			t := view.Table{
				Columns: []view.Column{{Name: "Plugin"}, {Name: "Version"}, {Name: "Index"},
					{Name: "Installed"}, {Name: "Safety"}, {Name: "Summary"}},
				Empty: "nothing matches",
			}
			for _, r := range rows {
				installed := ""
				if r.Installed != "" {
					installed = r.Installed
				}
				t.Rows = append(t.Rows, []string{r.Name, r.Version, r.Index, installed,
					r.Safety, r.Summary})
			}
			if len(problems) == 0 {
				return renderView(cmd, opts, t)
			}
			// Rows from the indexes that answered, and beside them the ones
			// that did not — Sections.Warnings' own reason for existing: a
			// degraded page that looks complete is how a search for a plugin
			// the broken index carries comes back "not offered".
			return renderView(cmd, opts, view.Sections{
				Items:    []view.Section{{ID: "plugins", Title: "Plugins", View: t}},
				Warnings: asWarnings(problems),
			})
		},
	}
	cmd.Flags().StringVar(&safety, "safety", "",
		"only plugins claiming a capability of this class (read|write|destructive)")
	return cmd
}

// outdatedRow is one row of `rta plugin outdated`. An index that now claims an
// older version than the one installed is said to, in the cell that names the
// claim: upgrading would move the plugin back, which it asks about first. So is one
// that claims another build of the same version, which reads as no difference at all.
func outdatedRow(r plugindist.OutdatedRow) []string {
	available := r.AvailableVersion
	switch {
	case r.Problem != "":
		available = r.Problem
	case r.Older:
		available += " (older)"
	case r.Rebuilt:
		available += " (rebuilt)"
	}
	return []string{r.Name, r.InstalledVersion, available, r.Index}
}

// newPluginOutdatedCommand implements `rta plugin outdated`: search's own
// "answers from the manifests alone" restraint, scoped to what is installed
// and turned into a comparison instead of a listing.
func newPluginOutdatedCommand(opts *globalOpts) *cobra.Command {
	var index string
	cmd := &cobra.Command{
		Use:         "outdated",
		Annotations: readOnly(),
		Short:       "List installed plugins whose index no longer agrees with what is installed",
		Long: "Compares each installed plugin's version, and the download it came in, against\n" +
			"what its index currently claims. Like search, nothing is fetched or executed —\n" +
			"this is a hint worth a look, not a verdict: `rta plugin upgrade <name>` is what\n" +
			"actually verifies the bytes and reports whether anything a grant hangs off\n" +
			"changed. Another build under the version installed is listed as rebuilt.\n\n" +
			"What it \"currently\" claims is the index as `rta plugin index update` last\n" +
			"left it.\n\n" +
			"`--index` asks the same question of one supply chain, the same name\n" +
			"`rta plugin upgrade --all --index` sweeps.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The table even when nothing is listed, and the sentence beside
			// it for a screen: see view.Table.Empty.
			t := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Installed"},
				{Name: "Available"}, {Name: "Index"}}}
			if len(plugindist.ReadLock()) == 0 {
				t.Empty = "no plugin is installed"
				return renderView(cmd, opts, t)
			}
			rows := plugindist.Outdated()
			if index != "" {
				kept := rows[:0]
				for _, r := range rows {
					if r.Index == index {
						kept = append(kept, r)
					}
				}
				rows = kept
			}
			t.Empty = nothingOutdated(index)
			for _, r := range rows {
				t.Rows = append(t.Rows, outdatedRow(r))
			}
			return renderView(cmd, opts, t)
		},
	}
	cmd.Flags().StringVar(&index, "index", "",
		"only the plugins installed from this index")
	completeFlag(cmd, "index", completeAttachedIndexes)
	return cmd
}

func newPluginIndexCommand(opts *globalOpts) *cobra.Command {
	root := &cobra.Command{
		Use:   "index",
		Short: "Attach, refresh and detach plugin indexes",
		Long: "An index is a git repository of index/<name>.yaml manifests — claims\n" +
			"about plugins, searchable without downloading anything. rta shells out\n" +
			"to your git, so your remotes, proxies and credentials keep working —\n" +
			"except that a repository may not name a remote helper (`ext::` runs a\n" +
			"command line) and may not be fetched in cleartext.\n" +
			"Nothing is attached until you say so. `rta plugin index add official`\n" +
			"attaches the first-party index, the one name rta knows.",
		RunE: groupRunE,
	}
	var ref string
	add := &cobra.Command{
		Use:   "add <name> [repository]",
		Short: "Attach an index by cloning it",
		Long: "Clones repository as the index called name. `official` needs no\n" +
			"repository: it is the first-party index rta knows by name, and the\n" +
			"name is reserved for it.",
		Args: cobra.RangeArgs(1, 2),
		// The repository is an address, or a clone on this machine.
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) == 1 {
				return nil, cobra.ShellCompDirectiveFilterDirs
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			repository := ""
			if len(args) == 2 {
				repository = args[1]
			}
			addIndex := attachIndex
			if opts.dryRun {
				addIndex = plugindist.PreviewAddIndexAt
			}
			answered := whileItWorks(cmd, opts, nil)
			verr := addIndex(cmd.Context(), args[0], repository, ref)
			answered()
			if verr != nil {
				return verr
			}
			if repository == "" {
				repository, _ = plugindist.KnownIndexURL(args[0])
			}
			if opts.dryRun {
				return renderView(cmd, opts, view.KeyValue{Pairs: []view.Pair{
					{Key: "would attach", Value: args[0] + " (" + plugindist.OriginForDisplay(repository) + ")"},
					{Key: "not yet known", Value: "how many plugins it claims — that needs the clone this did not make"},
				}})
			}
			ix, _ := plugindist.IndexByName(args[0])
			listed, bad := plugindist.Manifests(ix)
			// Masked on the way out, the same as `index list`: a clone URL can
			// carry a token, and this pane is also `--output json` and
			// terminal scrollback. A URL with no userinfo comes back
			// unchanged, so the ordinary line is unaffected.
			pairs := []view.Pair{
				{Key: "attached", Value: args[0] + " (" + plugindist.OriginForDisplay(repository) + ")"},
				{Key: "claims", Value: format.CountOf(len(listed), "plugin")},
			}
			if ref != "" {
				pairs = append(pairs, view.Pair{Key: "pinned at", Value: plugindist.IndexPin(cmd.Context(), ix) + " — `index update` leaves it there"})
			}
			for _, verr := range bad {
				pairs = append(pairs, view.Pair{Key: "problem", Value: verr.Message})
			}
			return renderView(cmd, opts, view.KeyValue{Pairs: pairs})
		},
	}
	add.Flags().StringVar(&ref, "ref", "",
		"pin the index at this commit, or at the one this tag or branch names now; absent, it follows its default branch and `index update` moves it")
	root.AddCommand(add)
	root.AddCommand(&cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List attached indexes",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			indexes := plugindist.Indexes()
			// Origin is shown because it decides something: an index
			// attached from a path on this machine may name file://
			// artifacts and one attached from a network URL may not, so an
			// operator reading a refusal that says "attached from X" needs
			// somewhere to see what rta thinks X is. Until now nothing
			// showed where an attached index came from at all.
			//
			// Masked on the way out — an origin can carry a token, and a
			// table is also `--output json` and terminal scrollback.
			//
			// The table even when no index is attached, and the sentence
			// beside it for a screen: see view.Table.Empty.
			t := view.Table{Columns: []view.Column{{Name: "Index"}, {Name: "Origin"},
				{Name: "Pinned"}, {Name: "Plugins"}, {Name: "Problems"}},
				Empty: "no index is attached — " + plugindist.NoIndexAttached().Hint}
			var problems []*view.Error
			for _, ix := range indexes {
				listed, bad := plugindist.Manifests(ix)
				problems = append(problems, bad...)
				origin, verr := plugindist.IndexOrigin(cmd.Context(), ix)
				shown := plugindist.OriginForDisplay(origin)
				if verr != nil {
					// Not fatal: a listing that refused to name the other
					// indexes because one of them is odd would be a worse
					// answer than the odd one.
					shown = "unknown"
				}
				t.Rows = append(t.Rows, []string{ix.Name, shown, plugindist.IndexPin(cmd.Context(), ix),
					fmt.Sprint(len(listed)), fmt.Sprint(len(bad))})
			}
			if len(problems) == 0 {
				return renderView(cmd, opts, t)
			}
			// The count in the Problems column was the only place any of this
			// surfaced, and a count is not a reason: nothing anywhere would
			// name the file, or say which of the two an index of zero was.
			return renderView(cmd, opts, view.Sections{
				Items:    []view.Section{{ID: "indexes", Title: "Indexes", View: t}},
				Warnings: asWarnings(problems),
			})
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "update [name]",
		Short: "Bring one index up to date, or every one",
		Args:  cobra.MaximumNArgs(1), ValidArgsFunction: completeIndexes,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			updateIndex := updateIndexes
			body := "updated"
			if opts.dryRun {
				updateIndex = plugindist.PreviewUpdateIndex
				body = "would update"
			}
			answered := whileItWorks(cmd, opts, nil)
			verr := updateIndex(cmd.Context(), name)
			answered()
			if verr != nil {
				return verr
			}
			// A pinned index was left where it was attached, and "updated"
			// alone would read as "current" for it. Named here, with the ref,
			// so nobody waits for a pin to move.
			//
			// An index that moved is read again, because "updated" alone would
			// read as "readable" for it: the pull is refused when nothing in
			// the index can be read, and said nothing when only some of it
			// could not, so a manifest the upstream had just moved past this
			// rta was missing from search with no word of it from the command
			// that fetched it. Each is named, as `index list` names them.
			var pinned []string
			var unreadable []*view.Error
			for _, ix := range plugindist.Indexes() {
				if name != "" && ix.Name != name {
					continue
				}
				if ref := plugindist.IndexPin(cmd.Context(), ix); ref != "" {
					pinned = append(pinned, ix.Name+" (pinned at "+ref+", left there)")
					continue
				}
				if !opts.dryRun {
					_, bad := plugindist.Manifests(ix)
					unreadable = append(unreadable, bad...)
				}
			}
			if len(pinned) > 0 {
				body += "; " + strings.Join(pinned, ", ")
			}
			if len(unreadable) == 0 {
				return renderView(cmd, opts, view.Text{Body: body})
			}
			return renderView(cmd, opts, view.Sections{
				Items:    []view.Section{{ID: "update", Title: "Update", View: view.Text{Body: body}}},
				Warnings: asWarnings(unreadable),
			})
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "rm <name>",
		Short: "Detach an index",
		Long: "Refused while an installed plugin records this index as its provenance:\n" +
			"rta.lock exists to answer where a binary came from, and detaching the\n" +
			"answer would leave the question standing.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeIndexes,
		RunE: func(cmd *cobra.Command, args []string) error {
			removeIndex := plugindist.RemoveIndex
			body := "detached " + args[0]
			if opts.dryRun {
				removeIndex = plugindist.PreviewRemoveIndex
				body = "would detach " + args[0]
			}
			if verr := removeIndex(args[0]); verr != nil {
				return verr
			}
			return renderView(cmd, opts, view.Text{Body: body})
		},
	})
	return root
}

// newPluginManifestCommand implements `rta plugin manifest`: the producer side
// of an index, and the half that was missing.
//
// rta could read an index, search one, install from one and refuse an index
// that lied — and nothing anywhere helped anybody write one. So publishing a
// plugin meant hand-transcribing its declaration into YAML: every capability
// ID, its safety class, whether it needs a grant, and a sha256 per platform.
// That transcription is graded, and not by the person doing it — a slip
// surfaces at a stranger's `rta plugin install` as "index X claims Y and the
// binary disagrees", which is a true message pointing at somebody who is not
// reading it.
//
// Deriving it removes the step rather than checking it. rta already runs a
// plugin sandboxed to read its declaration on every load; doing it here and
// writing down what it says makes a manifest that disagrees with its artifact
// unrepresentable. What the author supplies is the one thing the artifact
// cannot know: where its bytes will be published.
func newPluginManifestCommand(opts *globalOpts) *cobra.Command {
	var (
		version   string
		homepage  string
		platforms []string
		checksums string
		binMember string
		indexDir  string
	)
	cmd := &cobra.Command{
		Use:         "manifest <binary>",
		Annotations: readOnly(outputExempt()),
		Short:       "Write an index manifest from a plugin binary's own declaration",
		Long: "Runs the binary the way a load does — sandboxed — and writes the index\n" +
			"entry its declaration implies: name, version, summary, every capability\n" +
			"with its safety class and grant flag, and every credential location it\n" +
			"asks for. None of that is typed, so none of it can drift from the\n" +
			"artifact.\n\n" +
			"You supply where the bytes will live:\n\n" +
			"    rta plugin manifest bin/rta-plugin-pg --version v1.2.0 \\\n" +
			"      --checksums dist/checksums.txt \\\n" +
			"      --platform linux/amd64=https://example.com/pg_linux_amd64.tar.gz\n\n" +
			"A platform whose artifact is a local file is hashed on the spot, and its\n" +
			"archive is opened to prove the `bin:` claim; anything else is looked up\n" +
			"in the checksums file by filename.\n\n" +
			"Prints the manifest, or writes it into an index with --index.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The report --index ends on is the one view this draws, so a
			// default nothing renders is refused here, before the manifest
			// lands in the index, and not for the bytes printed without it
			// (see annotOutputExempt).
			if indexDir != "" {
				if _, err := opts.format(); err != nil {
					return err
				}
			}
			req := plugindist.GenerateRequest{
				Binary:   args[0],
				Version:  version,
				Homepage: homepage,
			}
			for _, spec := range platforms {
				src, verr := parsePlatformSpec(spec, binMember)
				if verr != nil {
					return verr
				}
				req.Platforms = append(req.Platforms, src)
			}
			if checksums != "" {
				sums, verr := readChecksumsFile(checksums)
				if verr != nil {
					return verr
				}
				req.Checksums = sums
			}
			doc, m, verr := plugindist.Generate(cmd.Context(), req)
			if verr != nil {
				return verr
			}
			if indexDir == "" {
				// The file's exact bytes, not a rendering of them. This
				// command produces a document that goes into a git repository
				// and whose name is load-bearing; a caller redirecting it is
				// doing the ordinary thing, and a view wrapper would make
				// `> index/pg.yaml` write something an index refuses.
				_, err := cmd.OutOrStdout().Write(doc)
				return err
			}
			dest := filepath.Join(indexDir, plugindist.FileName(m))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return view.Errorf("plugin.manifest.write", "%v", err)
			}
			// Atomically, because this lands in a git repository somebody
			// commits. A truncated manifest is a claim about a plugin that
			// is not the claim anybody made, and the window a plain write
			// opens is exactly the one where a regeneration is interrupted
			// half way through an index.
			if err := atomicfile.Write(dest, doc, 0o644); err != nil {
				return view.Errorf("plugin.manifest.write", "%v", err)
			}
			return renderView(cmd, opts, view.KeyValue{Pairs: []view.Pair{
				{Key: "wrote", Value: dest},
				{Key: "version", Value: m.Version},
				{Key: "claims", Value: format.Count(len(m.Capabilities), "capability", "capabilities") +
					" — " + m.SafetyLine()},
				{Key: "platforms", Value: m.Offered()},
			}})
		},
	}
	cmd.Flags().StringVar(&version, "version", "",
		"version to claim (default: what the binary declares)")
	cmd.Flags().StringVar(&homepage, "homepage", "", "where a person reads more, as an https URL")
	// Worded so the first word is not a literal: the help renderer
	// sentence-cases a flag's description, and `<Os>/<Arch>` is a platform
	// the manifest grammar refuses.
	cmd.Flags().StringArrayVar(&platforms, "platform", nil,
		"one <os>/<arch>=<url or local file>, repeated once per artifact")
	cmd.Flags().StringVar(&checksums, "checksums", "",
		"file of `<sha256>  <file>` lines covering the artifacts")
	cmd.Flags().StringVar(&binMember, "bin", "",
		"where the binary sits inside a .tar.gz artifact (default: rta-plugin-<name>)")
	cmd.Flags().StringVar(&indexDir, "index", "",
		"index directory to write index/<name>.yaml into, instead of printing")
	completeFiles(cmd, "platform", "checksums")
	completeDirs(cmd, "index")
	return cmd
}

// readChecksumsFile is --checksums, read no further than a checksums file may
// be (plugindist.ReadChecksums). It was read whole before its size was looked
// at, so a path naming something else — a release archive given in the wrong
// flag, a device — cost its whole size in memory to be refused, and one that
// never ends was read until memory ran out: /dev/zero took seven gigabytes in
// eight seconds and was still reading.
func readChecksumsFile(path string) (map[string]string, *view.Error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, view.Errorf("plugin.manifest.checksums", "%v", err)
	}
	defer func() { _ = f.Close() }()
	return plugindist.ReadChecksums(f)
}

// parsePlatformSpec reads `<os>/<arch>=<url>`.
//
// A value with no URL scheme is a path on this machine, and it is turned into
// the absolute file:// URL a manifest requires. That is the whole local
// rehearsal story: build the plugins, point at the files, and the index that
// comes out is one `rta plugin install` genuinely works against — the same
// fetch, the same hash, the same sandboxed declaration check as a published
// one, minus the publishing.
func parsePlatformSpec(spec, binMember string) (plugindist.PlatformSource, *view.Error) {
	bad := func(format string, args ...any) *view.Error {
		return view.Errorf("plugin.manifest.platform", format, args...).
			WithHint("`--platform <os>/<arch>=<url>`, for example " +
				"linux/amd64=https://example.com/pg_linux_amd64.tar.gz")
	}
	target, location, ok := strings.Cut(spec, "=")
	if !ok || location == "" {
		return plugindist.PlatformSource{}, bad("%q states no artifact", spec)
	}
	goos, goarch, ok := strings.Cut(target, "/")
	if !ok || goos == "" || goarch == "" {
		return plugindist.PlatformSource{}, bad("%q does not start with <os>/<arch>", spec)
	}
	if !strings.Contains(location, "://") {
		abs, err := filepath.Abs(location)
		if err != nil {
			return plugindist.PlatformSource{}, bad("%s: %v", location, err)
		}
		if _, err := os.Stat(abs); err != nil {
			return plugindist.PlatformSource{}, view.Errorf("plugin.manifest.platform",
				"%s: %v", location, err).
				WithHint("a value with no scheme is a file on this machine; " +
					"a published artifact needs its https:// URL")
		}
		location = "file://" + abs
	}
	return plugindist.PlatformSource{OS: goos, Arch: goarch, URL: location, Bin: binMember}, nil
}
