package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/tui"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newPluginCommand is everything to do with plugins: the inventory, and the
// authoring commands.
//
// One namespace, not two. `rta plugins` was a separate top-level command
// until it became `rta plugin list`, because two entries one letter apart in
// the same list is a thing people get wrong every time — and because every
// other listing in rta is `<namespace> list`, a convention sdktest enforces
// on plugin authors and rta was not following itself.
//
// The ordering matters more than it looks: `list` is what almost everybody
// wants and `new`/`dev` are for the far smaller number of people writing a
// plugin. Keeping them in one namespace costs the reader one line of help and
// saves them the guess.
func newPluginCommand(reg *registry.Registry, version string, opts *globalOpts) *cobra.Command {
	root := &cobra.Command{
		Use:   "plugin",
		Short: "Find, install, upgrade and write plugins",
		Long: "A plugin is a program that returns a declaration and serves it over\n" +
			"gRPC; rta launches it and renders what it declares on every surface.\n" +
			"rta finds anything named " + pluginhost.Prefix + "* on your $PATH and runs it once\n" +
			"you have approved that artifact — `rta plugin trust`.\n\n" +
			"`rta plugin list` is the inventory, built-in plugins and installed ones alike, and\n" +
			"says where each came from once any is not built in; `new` and `dev` are for\n" +
			"writing one.",
		RunE: groupRunE,
	}
	root.AddCommand(newPluginListCommand(reg, opts))
	root.AddCommand(newPluginTrustCommand(opts))
	root.AddCommand(newPluginUntrustCommand(opts))
	root.AddCommand(newPluginAccessCommand(opts))
	root.AddCommand(newPluginNewCommand(version, opts))
	root.AddCommand(newPluginDevCommand(reg, version, opts))
	install := newPluginInstallCommand(opts)
	withFirstPartyOffer(install, opts)
	root.AddCommand(install)
	root.AddCommand(newPluginUpgradeCommand(opts))
	root.AddCommand(newPluginOutdatedCommand(opts))
	root.AddCommand(newPluginRemoveCommand(opts))
	root.AddCommand(newPluginPruneCommand(opts))
	root.AddCommand(newPluginSearchCommand(opts))
	root.AddCommand(newPluginManifestCommand(opts))
	root.AddCommand(newPluginDocCommand(opts))
	root.AddCommand(newPluginIndexCommand(opts))
	return root
}

// newPluginAccessCommand implements `rta plugin access`: the second decision,
// after trust and separate from it.
//
// On the platforms that confine plugins, a standard list of credential
// locations is denied to all of them — a weather plugin has no business
// reading a kubeconfig. (macOS always confines; Linux confines under
// `confine: strict`, and says which through `rta doctor` and confinementLine
// below. The access record still governs what a plugin *declares* it needs on
// every platform, which is what these commands edit; what changes is whether
// anything enforces the denial.) Some plugins exist to use one, and for those
// the denial is not caution but breakage: `~/.kube` was denied from the first
// commit of the plugin host, and both plugins/kube and plugins/cnpg were unable
// to read a kubeconfig at all on macOS, which is to say unable to do anything.
//
// The plugin declares what it needs; this is where somebody decides. Two
// commands rather than one, because "these bytes may run" and "these bytes may
// read my cluster credentials" are different questions and an answer to the
// first must not stand in for the second. Both attach to the digest, so a
// rebuild asks both again.
//
// A noun with add and rm, as lock, index and hosts are, and not a verb of its
// own: it was `allow`, which named two other acts as well (a standing grant to
// an agent, and once the answer to a parked call), and `rta plugin access add kube`
// read as letting an agent use kube, which it never did.
func newPluginAccessCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "access",
		Short: "The credential locations plugins ask to read, and what they may",
		Long: "Where plugins run confined, rta denies them a standard list of\n" +
			"credential locations — see `rta doctor` for whether this platform is one.\n" +
			"A plugin that exists to use one declares which, and `rta plugin access add`\n" +
			"is where you decide.\n\n" +
			"Separate from `rta plugin trust` on purpose: running an artifact and\n" +
			"letting it read your credentials are different decisions. Both attach to\n" +
			"the artifact's digest, so rebuilding a plugin asks again.\n\n" +
			"Alone, it lists what every loaded plugin asks for and what it has.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			return cli.Render(cmd.OutOrStdout(), needsInventory(), renderOptions(cmd, format, opts.noColor))
		},
	}
	cmd.AddCommand(newPluginAccessAddCommand(opts), newPluginAccessRmCommand(opts))
	return cmd
}

// newPluginAccessAddCommand gives a plugin a location it asked for.
//
// **Only what the plugin declared.** An operator cannot give access to a
// location the artifact never asked for: that would be handing out access
// nobody requested, and the request is the only reason there is anything to
// weigh.
func newPluginAccessAddCommand(opts *globalOpts) *cobra.Command {
	var named []string
	cmd := &cobra.Command{
		Use:   "add <name> [location...]",
		Short: "Let a plugin read a credential location it declares it needs, or a path you name",
		Long: "With no location, the plugin may read everything it declares; with\n" +
			"some, those, beside what it already had. Only `rta plugin access rm`\n" +
			"takes access back.\n\n" +
			"--path names a directory or a file for it to read under `confine: strict`,\n" +
			"which otherwise lets it open nothing in your home directory: a CA kept in\n" +
			"~/certs. Read only, and never rta's own state, a credential location\n" +
			"(those are a plugin's to ask for), or the home directory itself. Given\n" +
			"alone, it adds the path and nothing the plugin declares.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			c, verr := loadedByName(args[0])
			if verr != nil {
				return verr
			}
			if len(named) > 0 && len(args) == 1 {
				return addPaths(cmd, opts, format, c, named)
			}
			declared := c.Declared.Needs
			if len(declared) == 0 {
				// Named by digest, because the declaration is the artifact's
				// and not the plugin's. Somebody whose installed copy is
				// older than the source they are reading gets this refusal,
				// and the digest is the thread that leads them to why.
				return view.Errorf("plugin.access.none",
					"%s@%s declares no credential location it needs",
					args[0], c.Identity.Short()).
					WithHint("nothing to give — a plugin only reaches a denied location " +
						"when its own declaration asks for one, and this is the " +
						"declaration of the artifact rta loaded")
			}
			want, verr := chosenNeeds(args[0], args[1:], declared)
			if verr != nil {
				return verr
			}
			union := mergedAccess(grantedOf(declared, plugintrust.Load().Allowed(c.Identity.Digest)), want)
			label, next := "access added", "it applies on your next `rta` command — the plugin is "+
				"relaunched with that location left out of its sandbox"
			if opts.dryRun {
				label, next = "would add access", "run without --dry-run to actually add it"
			} else if verr := plugintrust.Allow(c.Identity.Digest, union); verr != nil {
				return verr
			}
			if len(named) > 0 {
				if verr := recordPaths(opts, c, named); verr != nil {
					return verr
				}
			}
			pairs := []view.Pair{
				{Key: label, Value: c.Declared.Name},
				{Key: "digest", Value: c.Identity.Digest},
			}
			for _, loc := range union {
				pairs = append(pairs, view.Pair{Key: "may read", Value: needLine(plugin.Need(loc))})
			}
			pairs = append(pairs, pathPairs(c, named)...)
			pairs = append(pairs, view.Pair{Key: "next", Value: next})
			return cli.Render(cmd.OutOrStdout(), view.KeyValue{Pairs: pairs}, renderOptions(cmd, format, opts.noColor))
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			// The plugins that ask for something first, then that plugin's own
			// declared locations — never the whole closed set, because a
			// location the artifact did not ask for cannot be given.
			var out []cobra.Completion
			if len(args) == 0 {
				for _, c := range loadedPlugins {
					if len(c.Declared.Needs) > 0 {
						out = append(out, cobra.CompletionWithDesc(c.Declared.Name,
							"asks for "+needNames(c.Declared.Needs)))
					}
				}
				return out, cobra.ShellCompDirectiveNoFileComp
			}
			c, verr := loadedByName(args[0])
			if verr != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			for _, n := range c.Declared.Needs {
				if !containsArg(args[1:], string(n)) {
					out = append(out, cobra.CompletionWithDesc(string(n), pluginhost.Tier2Path(n)))
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().StringSliceVar(&named, "path", nil,
		"a directory or file it may read under confine: strict (repeatable)")
	completeFiles(cmd, "path")
	return cmd
}

// accessRemovedNext is what both forms of a removal say comes after it.
const accessRemovedNext = "it applies on your next `rta` command; a plugin that runs in another session keeps what it was " +
	"started with — restart `rta mcp serve` or the TUI to be rid of that"

// newPluginAccessRmCommand takes it back.
//
// Its own command rather than `add` with no locations, because taking access
// away has to be something somebody typed on purpose. `add x` with an empty
// list would be one keystroke away from `add x`, and the two would mean
// opposite things.
//
// The locations it names are checked against the record and not against the
// declaration: a record can hold a location a newer build no longer declares,
// and the way to clear one is to name it.
func newPluginAccessRmCommand(opts *globalOpts) *cobra.Command {
	var named []string
	cmd := &cobra.Command{
		Use:   "rm <name> [location...]",
		Short: "Take back a plugin's access to the locations it was given",
		Long: "The plugin keeps running — this takes back only what `rta plugin access add`\n" +
			"gave it, so the next call that wanted the file fails and says so. With no\n" +
			"location, everything it was given, the paths named for it included; with\n" +
			"some, those. --path takes back a path named for it, and only that.\n\n" +
			"What a plugin may read is fixed when its process starts, so one that runs\n" +
			"in another session keeps it — restart `rta mcp serve` or the TUI to be\n" +
			"rid of that.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			c, verr := loadedByName(args[0])
			if verr != nil {
				return verr
			}
			if len(named) > 0 {
				return removePaths(cmd, opts, format, c, named)
			}
			had := plugintrust.Load().Allowed(c.Identity.Digest)
			if len(had) == 0 && len(args) == 1 && len(plugintrust.Load().Paths(c.Identity.Digest)) > 0 {
				return removePaths(cmd, opts, format, c, nil)
			}
			if len(had) == 0 {
				return view.Errorf("plugin.access.empty",
					"%s has no access to any credential location", args[0]).
					WithHint("nothing to take back")
			}
			gone, kept := had, []string(nil)
			if len(args) > 1 {
				gone, kept = nil, nil
				for _, a := range args[1:] {
					if !slices.Contains(had, a) {
						return view.Errorf("plugin.access.unheld",
							"%s has no access to %q", args[0], a).
							WithHint("it may read " + strings.Join(had, ", "))
					}
				}
				for _, h := range had {
					if slices.Contains(args[1:], h) {
						gone = append(gone, h)
					} else {
						kept = append(kept, h)
					}
				}
			}
			label, next := "access removed", accessRemovedNext
			if opts.dryRun {
				label, next = "would remove access", "run without --dry-run to actually remove it"
			} else if verr := plugintrust.Allow(c.Identity.Digest, kept); verr != nil {
				return verr
			}
			// Everything it was given, with no location named, is the paths too.
			var dropped []string
			if len(args) == 1 {
				dropped = plugintrust.Load().Paths(c.Identity.Digest)
				if !opts.dryRun && len(dropped) > 0 {
					if verr := plugintrust.AllowPaths(c.Identity.Digest, nil); verr != nil {
						return verr
					}
				}
			}
			pairs := []view.Pair{
				{Key: label, Value: c.Declared.Name},
				{Key: "digest", Value: c.Identity.Digest},
			}
			for _, loc := range gone {
				pairs = append(pairs, view.Pair{Key: "no longer reads", Value: needLine(plugin.Need(loc))})
			}
			for _, loc := range kept {
				pairs = append(pairs, view.Pair{Key: "still reads", Value: needLine(plugin.Need(loc))})
			}
			for _, p := range dropped {
				pairs = append(pairs, view.Pair{Key: "no longer reads", Value: p})
			}
			pairs = append(pairs, view.Pair{Key: "next", Value: next})
			return cli.Render(cmd.OutOrStdout(), view.KeyValue{Pairs: pairs}, renderOptions(cmd, format, opts.noColor))
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			var out []cobra.Completion
			set := plugintrust.Load()
			if len(args) == 0 {
				for _, c := range loadedPlugins {
					if len(set.Allowed(c.Identity.Digest)) > 0 {
						out = append(out, c.Declared.Name)
					}
				}
				return out, cobra.ShellCompDirectiveNoFileComp
			}
			c, verr := loadedByName(args[0])
			if verr != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			for _, h := range set.Allowed(c.Identity.Digest) {
				if !containsArg(args[1:], h) {
					out = append(out, cobra.CompletionWithDesc(h, pluginhost.Tier2Path(plugin.Need(h))))
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().StringSliceVar(&named, "path", nil, "a path named for it to take back (repeatable)")
	completeFlag(cmd, "path", func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		c, verr := loadedByName(args[0])
		if verr != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return plugintrust.Load().Paths(c.Identity.Digest), cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

// needsInventory is every loaded plugin that asks for a credential location,
// and what it has been given.
//
// Only the ones that ask. A table listing every installed plugin with an empty
// column is a table nobody reads, and the column's arrival is itself the news:
// a plugin appearing here is a plugin that wants something.
func needsInventory() view.View {
	set := plugintrust.Load()
	t := view.Table{Columns: []view.Column{
		{Name: "Plugin"}, {Name: "Asks For"}, {Name: "Status", Kind: view.KindStatus},
		{Name: "Next"},
	}}
	// And the paths named for a plugin, in a column of their own once any
	// plugin has one: an operator's decision is as much what a plugin may
	// read as its own request is, and this is the page that answers it.
	named := slices.ContainsFunc(loadedPlugins, func(c *pluginhost.Client) bool {
		return len(set.Paths(c.Identity.Digest)) > 0
	})
	if named {
		t.Columns = append(t.Columns, view.Column{Name: "Named Paths"})
	}
	for _, c := range loadedPlugins {
		paths := set.Paths(c.Identity.Digest)
		if len(c.Declared.Needs) == 0 && len(paths) == 0 {
			continue
		}
		allowed := set.Allowed(c.Identity.Digest)
		status, action := "warn", "rta plugin access add "+c.Declared.Name
		if len(ungranted(c.Declared.Needs, allowed)) == 0 {
			status, action = "ok", "—"
		}
		asks := needNames(c.Declared.Needs)
		if len(c.Declared.Needs) == 0 {
			asks = "—"
		}
		// A named path a launch now leaves out (pluginhost.ResolveAllowing): it
		// was swapped for, or now leads to, what CheckPath refuses. Marked, and
		// its removal is the next step once nothing else is.
		shown := make([]string, len(paths))
		for i, p := range paths {
			shown[i] = p
			if _, verr := pluginhost.CheckPath(p); verr != nil {
				shown[i] = p + " (not given: " + verr.Message + ")"
				if status == "ok" {
					status, action = "warn", "rta plugin access rm "+c.Declared.Name+" --path "+p
				}
			}
		}
		row := []view.Cell{view.Plain(c.Declared.Name), view.Plain(asks), view.Plain(status), view.Plain(action)}
		if named {
			row = append(row, view.Plain(dashIfNone(strings.Join(shown, ", "))))
		}
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	// The table even when nothing asks, and the sentence beside it for a
	// screen: see view.Table.Empty.
	if t.Total == 0 {
		t.Empty = "No installed plugin asks for a credential location."
	}
	return t
}

// loadedByName finds a loaded plugin, which is also the check that it is
// trusted: an untrusted artifact is never launched, so it has no declaration
// and nothing here could know what it asks for.
func loadedByName(name string) (*pluginhost.Client, *view.Error) {
	for _, c := range loadedPlugins {
		if c.Declared.Name == name {
			return c, nil
		}
	}
	return nil, view.Errorf("plugin.access.notloaded", "no loaded plugin called %q", textclean.Address(name)).
		WithHint("`rta plugin list` shows what is loaded; an artifact that is not trusted " +
			"is never run, so rta cannot know what it declares")
}

// chosenNeeds is what the operator asked for, refusing anything the plugin did
// not declare.
func chosenNeeds(name string, asked []string, declared []plugin.Need) ([]plugin.Need, *view.Error) {
	if len(asked) == 0 {
		return declared, nil
	}
	var out []plugin.Need
	for _, a := range asked {
		n := plugin.Need(a)
		if !slices.Contains(declared, n) {
			return nil, view.Errorf("plugin.access.undeclared",
				"%s does not ask for %q", name, a).
				WithHint("it declares " + needNames(declared) + " — a location the artifact " +
					"never asked for is access nobody requested")
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// mergedAccess unions want into had, so a second `access add` naming a
// different location adds to what an earlier one already gave rather than
// replacing it.
//
// plugintrust.Allow stores exactly the list it is given, and `access rm` is
// its own command "because taking access away has to be something somebody
// typed on purpose" (see its own doc comment). add calling Allow with
// only the locations named in one invocation would silently withdraw
// whatever an earlier call had given — the same removal rm exists
// to make deliberate, reached by accident instead.
func mergedAccess(had []string, want []plugin.Need) []string {
	union := append([]string{}, had...)
	for _, n := range want {
		if !slices.Contains(union, string(n)) {
			union = append(union, string(n))
		}
	}
	return union
}

// needLine is a need and the path it names, because "kubeconfig" is the label
// and `~/.kube` is the thing being handed over.
func needLine(n plugin.Need) string {
	if p := pluginhost.Tier2Path(n); p != "" {
		return string(n) + " (" + p + ")"
	}
	return string(n)
}

// grantedOf is the part of a stored grant the plugin declared, which is what
// the sandbox opens: pluginhost reads the record the same way. A location the
// record holds and the declaration does not name opens nothing, so it is
// carried into no new grant and counted by no status — a table reading the
// record's length said "ok" for a plugin given ssh that asked for
// kubeconfig, and had its kubeconfig denied.
func grantedOf(declared []plugin.Need, allowed []string) []string {
	var out []string
	for _, n := range declared {
		if slices.Contains(allowed, string(n)) {
			out = append(out, string(n))
		}
	}
	return out
}

// ungranted is what a plugin asked for and has not been given.
func ungranted(declared []plugin.Need, allowed []string) []plugin.Need {
	var out []plugin.Need
	for _, n := range declared {
		if !slices.Contains(allowed, string(n)) {
			out = append(out, n)
		}
	}
	return out
}

func needNames(ns []plugin.Need) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = string(n)
	}
	return strings.Join(out, ", ")
}

// programsHere is where each program p declares it runs (plugin.Plugin.Runs)
// is found on this machine, as one line, and the ones found nowhere.
//
// Looked up the way the plugin will start it. exec.Command resolves a bare
// name on $PATH, which is rta's own — pluginhost hands it through — and
// takes a name with a separator as the file it names; exec.LookPath is that
// same rule. A program the operator chose with the declared setting, from
// the applied section, is looked up in Name's place, so a machine running
// tofu through terraform's `binary` is not told terraform is missing.
func programsHere(p plugin.Plugin, section map[string]any) (line string, missing []string) {
	parts := make([]string, len(p.Runs))
	for i, r := range p.Runs {
		name := r.Name
		if r.Setting != "" {
			if v, ok := config.SectionValue(section, r.Setting); ok {
				if s, ok := v.(string); ok && s != "" {
					name = s
				}
			}
		}
		where, err := exec.LookPath(name)
		if err != nil {
			parts[i] = name + " (not found)"
			missing = append(missing, name)
			continue
		}
		parts[i] = name + " (" + where + ")"
	}
	return strings.Join(parts, ", "), missing
}

// runsSentence is Plugin.Runs as the README says it, for a reader on another
// machine: what to install, and which setting chooses another program.
func runsSentence(runs []plugin.Program) string {
	names := make([]string, len(runs))
	for i, r := range runs {
		names[i] = "`" + r.Name + "`"
		if r.Setting != "" {
			names[i] += " (or the program the `" + r.Setting + "` setting names)"
		}
	}
	it := "it is"
	if len(runs) > 1 {
		it = "each is"
	}
	return "Runs " + format.And(names) + ", looked up on $PATH: `rta doctor` says whether " + it + " found."
}

func containsArg(args []string, want string) bool { return slices.Contains(args, want) }

// newPluginTrustCommand implements `rta plugin trust`: the decision that lets
// an artifact run at all.
//
// Bare, it lists what has been found and refused. With a name, it approves
// that artifact — and it prints what it is approving first, because the whole
// value of the step is that somebody looked.
//
// Nothing here executes the binary. That is the point: rta cannot show what an
// untrusted plugin declares, because asking it would be the thing being
// decided about. What it can show is what the filesystem says — where the file
// is, how big it is, when it was written, and the digest the approval attaches
// to — and the operator brings everything else they know about where it came
// from.
//
// Those facts are printed *with* the approval rather than before it behind a
// prompt, and that is a judgement rather than an omission: typing `rta plugin
// trust weather` is already the deliberate act, and a confirmation on top of
// an explicit command is the kind of friction people learn to answer without
// reading. What the output is for is the moment after — a size or a timestamp
// that is not what you expected is a thing to act on, and `rta plugin untrust`
// is one command away.
func newPluginTrustCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trust [name]",
		Short: "Allow a discovered plugin artifact to run",
		Long: "A binary on your $PATH is not consent. rta loads a plugin by *running*\n" +
			"it, so an unapproved `" + pluginhost.Prefix + "*` would execute before anybody\n" +
			"typed a command naming it — including during shell completion.\n\n" +
			"Trust attaches to the artifact's content digest, not its name, so\n" +
			"rebuilding or replacing a plugin needs approving again. That is the\n" +
			"feature: a plugin's bytes changing under a name you already approved is\n" +
			"the event worth stopping for.\n\n" +
			"With no argument, lists what was found and not run.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			render := func(v view.View) error {
				return cli.Render(cmd.OutOrStdout(), v,
					renderOptions(cmd, format, opts.noColor))
			}
			if len(args) == 0 {
				return render(trustInventory())
			}
			found, verr := discovered(args[0])
			if verr != nil {
				return verr
			}
			trustedLabel := "trusted"
			if opts.dryRun {
				trustedLabel = "would trust"
			} else if verr := plugintrust.Add(found.Digest, found.Name, found.Path); verr != nil {
				return verr
			}
			pairs := []view.Pair{
				{Key: trustedLabel, Value: found.Name},
				{Key: "artifact", Value: found.Path},
				{Key: "digest", Value: found.Digest},
			}
			if info, err := os.Stat(found.Path); err == nil {
				pairs = append(pairs,
					view.Pair{Key: "size", Value: humanBytes(info.Size())},
					view.Pair{Key: "modified", Value: whenSaid(info.ModTime())})
			}
			// Conditional, because trust never runs the artifact and so cannot
			// know what it declares: the namespace has to be the one its file
			// is named for, and a file that declares another is refused at
			// load with a notice that says so, on every command.
			next := "it loads on your next `rta` command if it declares the namespace `" + found.Name +
				"`, the one its file name gives — `rta plugin list` shows what it declares"
			if opts.dryRun {
				next = "run without --dry-run to actually trust it"
			}
			pairs = append(pairs, view.Pair{Key: "next", Value: next})
			return render(view.KeyValue{Pairs: pairs})
		},
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			// Only the ones that are actually waiting: completing a plugin
			// that is already trusted offers a keystroke that does nothing.
			waiting := untrustedPlugins()
			out := make([]cobra.Completion, 0, len(waiting))
			for _, u := range waiting {
				out = append(out, cobra.CompletionWithDesc(u.Name, u.Short()+" — "+u.Path))
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
	}
	return cmd
}

// newPluginUntrustCommand takes an approval back.
//
// By name as well as by digest, because that is how somebody reaches for it in
// the moment they want it: an operator taking a plugin back has a name in
// their head, and every digest that name ever had is a thing they want gone.
func newPluginUntrustCommand(opts *globalOpts) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "untrust <name|digest> | --all",
		Short: "Withdraw approval from a plugin artifact",
		Long: "Removes every approval recorded under a name, or the one matching a\n" +
			"digest prefix. The binary is left exactly where it is, because deleting\n" +
			"somebody's file is not what \"I no longer trust this\" asked for.\n\n" +
			"Trust is checked before a plugin's process is started, so one that runs\n" +
			"already goes on in its session — restart `rta mcp serve` or the TUI to\n" +
			"be rid of it.\n\n" +
			"`--all` withdraws every approval you have recorded. Anything trusted by\n" +
			"the system root is left alone: rta reads that file and never writes it.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			which, verr := bulkScope(cmd, args, all, "plugin.untrust.scope", "untrust")
			if verr != nil {
				return verr
			}
			if all {
				return runPluginUntrustAll(cmd, opts)
			}
			var n int
			if opts.dryRun {
				n, verr = plugintrust.PreviewRemove(which)
			} else {
				n, verr = plugintrust.Remove(which)
			}
			if verr != nil {
				return verr
			}
			if n == 0 {
				return view.Errorf("plugin.untrust.unknown",
					"nothing trusted is called %q", textclean.Address(which)).
					WithHint("`rta plugin trust` with no argument lists what is waiting; " +
						"`rta doctor` lists what is trusted")
			}
			// Asked rather than assumed: the approval withdrawn can be the
			// operator's copy of an artifact the system root trusts as well,
			// which goes on loading from the entry underneath.
			still := len(plugintrust.SystemTrusted(which))
			next := "it will not load again; a session already running keeps what it loaded — " +
				"restart `rta mcp serve` or the TUI to be rid of it"
			switch {
			case opts.dryRun && still > 0:
				next = "run without --dry-run to withdraw your approval; the system root trusts it as well, " +
					"so it would keep loading"
			case opts.dryRun:
				next = "run without --dry-run to withdraw it"
			case still > 0:
				next = stillLoading
			}
			return renderView(cmd, opts, untrustAnswer(which, n, still, next, opts.dryRun))
		},
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			var out []cobra.Completion
			for _, e := range plugintrust.Load().Entries() {
				// Every name the artifact has been trusted under, because
				// untrust accepts every one of them and a completion that
				// offered fewer would be the shell disagreeing with the
				// command it completes.
				for _, name := range e.Names {
					out = append(out, cobra.CompletionWithDesc(name, e.Short()+" — "+e.Path))
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "withdraw every approval you have recorded")
	return cmd
}

// untrustAnswer is what plugin untrust answers, by name and with --all alike,
// so a script reads one shape from both: what was withdrawn, how many
// approvals that was, the record it was withdrawn from, and what that means
// for a session already running.
//
// What was withdrawn goes under the key plugin trust puts what it approved
// under, so the two answers read as the pair they are. The count has a line of
// its own because one name can stand for several approvals — a digest for
// every build it was trusted under — and that number is what the command did.
// It says "withdrawn" and not just "approvals": a bare `approvals 1` under
// `untrusted hello` reads as one still standing, which is the opposite of the
// answer, and sent the person who had just taken their only approval back to
// check. So the line after it says what is left of the operator's own record,
// and for a preview what would be.
// The record is named because it is the file the command wrote, and the one
// `rta doctor` reads back.
//
// system is how many artifacts the system root trusts that the command left
// trusted — every one it holds for --all, and the ones a name or digest also
// matches there for one. They have a line of their own whenever there are
// any, because they go on loading whatever the operator's record now says,
// and an answer about "every approval" or "it" that left them out would be a
// claim about the machine that is false.
func untrustAnswer(what string, approvals, system int, next string, dryRun bool) view.KeyValue {
	label, withdrawn, left := "untrusted", "approvals withdrawn", "approvals left"
	remaining := ownApprovals()
	if dryRun {
		label, withdrawn, left = "would untrust", "approvals to withdraw", "approvals left after"
		remaining = max(0, remaining-approvals)
	}
	pairs := []view.Pair{
		{Key: label, Value: what},
		{Key: withdrawn, Value: strconv.Itoa(approvals)},
		{Key: left, Value: strconv.Itoa(remaining)},
	}
	if system > 0 {
		pairs = append(pairs, view.Pair{Key: "left alone", Value: systemKeeps(system)})
	}
	return view.KeyValue{Pairs: append(pairs,
		view.Pair{Key: "record", Value: plugintrust.Path()},
		view.Pair{Key: "next", Value: next},
	)}
}

// ownApprovals is how many approvals the operator's own record holds: the
// system root's are not counted, since rta reads that file and never writes
// it, and an untrust cannot change them.
func ownApprovals() int {
	n := 0
	for _, e := range plugintrust.Load().Entries() {
		if !e.System {
			n++
		}
	}
	return n
}

// systemKeeps is what a withdrawal says of the n artifacts it left trusted by
// the system root: which root, that rta never writes it, and what to do
// instead. Said by untrust and by remove, whose answers each carry it as
// "left alone".
func systemKeeps(n int) string {
	return format.Count(n, "artifact", "artifacts") + " trusted by the system root at " +
		paths.System() + ", which rta reads and never writes; " + plugintrust.SystemHint
}

// systemTrustedAmong counts the digests the system root trusts as well, of
// those a remove took the operator's approval from: each is deleted from the
// store all the same (plugindist.withdrawStored), and goes on being trusted,
// so a copy of it anywhere else goes on loading.
func systemTrustedAmong(digests []string) int {
	n := 0
	for _, d := range digests {
		if len(plugintrust.SystemTrusted(d)) > 0 {
			n++
		}
	}
	return n
}

// stillLoading is what an untrust says of a plugin the system root trusts as
// well as the operator did: what went is the operator's approval and the
// credential grant it carried, since the system root's entry carries none.
const stillLoading = "it keeps loading: the system root trusts it as well, so what is withdrawn is " +
	"your approval and any location you allowed it"

// humanBytes is a file size a person reads without counting digits: the
// shared formatter, under a name that cannot be shadowed by the output format
// the commands here carry in a variable of their own.
func humanBytes(n int64) string { return format.Bytes(n) }

// whenSaid is a moment as a page about one thing says it, under a name of its
// own for humanBytes' reason.
func whenSaid(t time.Time) string { return format.When(t) }

// discovered finds one plugin by the name it is installed under, and hashes
// it. It refuses a name that is not on $PATH rather than trusting a digest
// nothing produced.
func discovered(name string) (pluginhost.Untrusted, *view.Error) {
	for _, f := range pluginhost.Discover() {
		if f.Name != name {
			continue
		}
		id, err := pluginhost.Identify(f.Path)
		if err != nil {
			return pluginhost.Untrusted{}, view.Errorf("plugin.trust.unreadable", "%v", err)
		}
		return pluginhost.Untrusted{Name: f.Name, Path: id.Path, Digest: id.Digest}, nil
	}
	// An address is typed here by a person who thinks that this takes one.
	shown := textclean.Address(name)
	return pluginhost.Untrusted{}, view.Errorf("plugin.trust.notfound",
		"no plugin called %q is installed", shown).
		WithHint(notFoundHint(shown))
}

// notFoundHint says why a plugin that was just built is not found. The place
// the docs and `plugin new` send an author to build it, ~/.local/bin, is on
// no $PATH until somebody put it there, and the failure that followed — two
// errors and an empty list — never said the directory was the problem.
//
// A path is not a name, and was answered as one: `rta plugin trust
// ./rta-plugin-weather` was told rta finds a plugin as
// `rta-plugin-./rta-plugin-weather` on $PATH. The argument is the name a plugin
// is installed under, and the person holding the file is told so, with the
// name the file announces when it announces one.
func notFoundHint(name string) string {
	if strings.ContainsRune(name, '/') {
		hint := "this takes the name a plugin is installed under, not a path: rta runs only what it finds on $PATH"
		if ns, ok := pluginhost.Namespace(filepath.Base(name)); ok && plugin.ValidName(ns) {
			hint += " — put " + filepath.Base(name) + " in a directory on $PATH, then `rta plugin trust " + ns + "`"
		}
		return hint
	}
	binary := pluginhost.BinaryName(name)
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, ".local", "bin")
		if info, err := os.Stat(filepath.Join(dir, binary)); err == nil && !info.IsDir() {
			return binary + " is in " + dir + ", and that directory is not on your $PATH — add it, " +
				"or build the plugin into one that is"
		}
	}
	return "rta finds a plugin as `" + binary + "` on your $PATH; " +
		"`rta plugin trust` with no argument lists what it found"
}

// untrustedPlugins is what discovery would refuse right now.
//
// Recomputed rather than read off the host, because this command runs *after*
// startup already skipped them and the operator may have installed one since —
// and because it is a filesystem question with a filesystem answer, needing no
// plugin to be running to ask it.
func untrustedPlugins() []pluginhost.Untrusted {
	trusted := plugintrust.Load()
	var out []pluginhost.Untrusted
	for _, f := range pluginhost.Discover() {
		id, err := pluginhost.Identify(f.Path)
		if err != nil || trusted.Trusts(id.Digest) {
			continue
		}
		out = append(out, pluginhost.Untrusted{Name: f.Name, Path: id.Path, Digest: id.Digest})
	}
	return out
}

// trustInventory is what `rta plugin trust` shows with no argument: what was
// found and not run, and what it would take to change that.
func trustInventory() view.View {
	t := view.Table{Columns: []view.Column{
		{Name: "Plugin"},
		{Name: "Digest"},
		{Name: "Artifact"},
		{Name: "To Load It"},
	}}
	for _, u := range untrustedPlugins() {
		t.Rows = append(t.Rows, []string{u.Name, u.Short(), u.Path, "rta plugin trust " + u.Name})
	}
	t.Total = len(t.Rows)
	// Nothing waiting is the table with no rows, and the sentence beside it
	// for a person (view.Table.Empty). It answered with key/value pairs
	// instead, so the listing changed shape on exactly the machine with
	// nothing to approve: `jq '.rows[]'` met pairs, and a script had to learn
	// two shapes to read one answer.
	if len(t.Rows) == 0 {
		t.Empty = "Nothing is waiting — every plugin found on $PATH is one you have approved (" +
			format.Count(plugintrust.Load().Len(), "artifact", "artifacts") + " trusted)."
	}
	return t
}

func newPluginNewCommand(version string, opts *globalOpts) *cobra.Command {
	var dir, module, rtaSource, reach string
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Scaffold a working plugin",
		Long: "Writes a plugin that builds and runs as it stands, rather than a\n" +
			"skeleton with TODOs in it — so the first run works, and every edit\n" +
			"after it is a change to something known-good.\n\n" +
			"<name> is the namespace: it becomes `rta <name> ...`, the prefix of\n" +
			"every capability ID, and part of the binary filename.\n\n" +
			"With --reaches, the plugin connects to a service: its settings, TLS,\n" +
			"the credential and the words for a connection that fails are in place,\n" +
			"and its one capability says whether the service answers.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if verr := checkName(name); verr != nil {
				return verr
			}
			// A name something here already answers to is a scaffold that
			// cannot load: `plugin dev` and every start refuse a namespace
			// that is taken, so the author's first run would be that refusal
			// about code they have not written yet. `rta plugin new sys`
			// wrote a plugin named after a built-in without a word.
			if installed != nil {
				if _, taken := installed.Origin(name); taken {
					return view.Errorf("plugin.taken", "%q is already the name of a plugin on this machine", name).
						WithHint("a namespace is one plugin's alone, so this one could never load — " +
							"pick a name `rta plugin list` does not show")
				}
			}
			s := scaffold{
				Name:   name,
				Binary: pluginhost.Prefix + name,
				Module: module,
				RtaMod: rtaModule,
			}
			if cmd.Flags().Changed("reaches") {
				role, verr := checkReaches(reach)
				if verr != nil {
					return verr
				}
				s.Reaches = role
			}
			if s.Module == "" {
				s.Module = s.Binary
			}
			if verr := checkModule(s.Module); verr != nil {
				return verr
			}
			if dir == "" {
				dir = s.Binary
			}
			if rtaSource == "" {
				rtaSource = findRta()
			}
			if rtaSource != "" {
				abs, err := filepath.Abs(rtaSource)
				if err != nil {
					return view.Errorf("plugin.badsource", "resolving %q: %v", rtaSource, err)
				}
				s.RtaPath = replacePath(abs, dir)
			} else {
				// The released module, at this rta's own version — a stranger
				// with a release binary needs no checkout of anything.
				s.RtaVersion = releasedVersion(version)
			}
			names, err := s.write(dir, opts.dryRun)
			if err != nil {
				return err
			}
			if !opts.dryRun {
				// Resolve the module graph now, so the very first `go build`
				// the author runs succeeds. Without it the scaffold is a
				// directory that does not compile — "go: updates to go.mod
				// needed" is the first thing a stranger sees, which is the
				// outcome writing a working template was meant to avoid.
				tidy := exec.CommandContext(cmd.Context(), "go", "mod", "tidy")
				tidy.Dir = dir
				if out, err := tidy.CombinedOutput(); err != nil {
					// A warning, not a failure, and on stderr beside the
					// answer rather than in it. The files are good; resolving
					// may need a network this machine does not have, and the
					// author can run one command. Deleting their new plugin
					// over it would be worse.
					fmt.Fprintf(cmd.ErrOrStderr(),
						"warning: `go mod tidy` in %s did not succeed, so the first build may fail:\n%s\n",
						dir, strings.TrimSpace(string(out)))
				}
			}
			return renderView(cmd, opts, scaffoldAnswer(s, dir, names, opts.dryRun))
		},
	}
	cmd.Flags().StringVar(&reach, "reaches", "", "write a plugin that connects to a service, reached by its url, "+
		"address or host (default: one that connects to nothing)")
	completeFlag(cmd, "reaches", completeReaches)
	cmd.Flags().StringVar(&dir, "dir", "", "where to write it (default: the binary name)")
	cmd.Flags().StringVar(&module, "module", "", "go module path (default: the binary name)")
	cmd.Flags().StringVar(&rtaSource, "rta-source", "",
		"build against this rta checkout (a `replace`) instead of the released module "+
			"(default: a checkout found by walking up from here or from the rta binary, if any)")
	// Both name a directory, so the shell does the listing. --rta-source also
	// offers the answer this command would compute for itself, because on most
	// machines there is exactly one and it is already known.
	completeDirs(cmd, "dir")
	completeFlag(cmd, "rta-source",
		func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if found := findRta(); found != "" {
				return []cobra.Completion{
					cobra.CompletionWithDesc(found, "the checkout rta found for itself"),
				}, cobra.ShellCompDirectiveFilterDirs
			}
			return nil, cobra.ShellCompDirectiveFilterDirs
		})
	// A new namespace is a name being invented, so there is nothing to
	// complete it from — and the filesystem is the wrong answer.
	cmd.ValidArgsFunction = cobra.NoFileCompletions
	return cmd
}

// newPluginDevCommand builds a plugin from source and uses it without
// installing it.
//
// The spawn is the ordinary one: `rta plugin dev`
// gets no confinement exemption and shares one code path with installed mode,
// because "works in dev, breaks for users" is what kills sandbox adoption —
// and a separate dev path would mean the fifteen-minute gate exercises a path
// no user ever runs. What dev changes is where the binary comes from, and
// nothing else.
//
// **It does not need `rta plugin trust`, and that is not an exception to the
// rule but the rule applied.** The trust gate exists because being on $PATH is
// not consent: nobody named the artifact, and it runs anyway. Here the operator
// named a source directory in the command they just typed, rta compiled it in
// front of them, and the binary exists only for the length of this run. The act
// of approval that a digest records has already happened, in a stronger form
// than a digest could carry. Confinement is a different question and still
// applies, which is why it is the same spawn.
func newPluginDevCommand(reg *registry.Registry, version string, opts *globalOpts) *cobra.Command {
	var keep bool
	cmd := &cobra.Command{
		Use: "dev [dir] [-- command args...]",
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			switch {
			case inCommandLine():
				return nil, cobra.ShellCompDirectiveDefault
			case len(args) == 0:
				return nil, cobra.ShellCompDirectiveFilterDirs
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		Annotations: outputExempt(),
		Short:       "Build a plugin from source and run it without installing",
		Long: "Compiles the plugin in [dir] (default: the current directory), loads it\n" +
			"exactly as an installed one is loaded, and reports what rta sees.\n\n" +
			"With arguments after `--`, runs that command with the plugin loaded:\n\n" +
			"    rta plugin dev -- hello greet world\n\n" +
			"The spawn path is the installed one, sandbox included. A dev mode that\n" +
			"skipped confinement would test something nobody ships.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, rest := ".", args
			// cobra hands everything after `--` in args too, so the first
			// element is a directory only when it is not part of the command
			// the author wants to run. A leading element that names an
			// existing directory is the directory; anything else is the
			// command.
			if len(args) > 0 && cmd.ArgsLenAtDash() > 0 {
				dir, rest = args[0], args[cmd.ArgsLenAtDash():]
			} else if cmd.ArgsLenAtDash() == 0 {
				rest = args
			} else if len(args) > 0 {
				dir, rest = args[0], nil
			}
			// Only the report is drawn in this command's format, so a default
			// nothing renders is refused for it here, before the build; a
			// command after `--` is held to the same check by the root it runs
			// in (see annotOutputExempt).
			if len(rest) == 0 {
				if _, err := opts.format(); err != nil {
					return err
				}
			}

			binary, cleanup, err := buildPlugin(cmd.Context(), dir, keep, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			defer cleanup()

			host := pluginhost.New()
			defer host.CloseAll()
			client, err := host.Open(cmd.Context(), binary)
			if err != nil {
				return devLoadError(err, "rta loads a plugin by running it and asking what it "+
					"declares; a failure here is usually a panic in Plugin() or a declaration "+
					"rta refuses — the message above says which")
			}
			// A declaration that asks for a credential location is honoured
			// here, and here only, for the reason dev mode is already exempt
			// from trust: compiling from a directory named in the command just
			// typed is a stronger act of approval than a digest in a file.
			//
			// Twice on purpose. The declaration is what says which locations,
			// and running the plugin is how a declaration is read — so the
			// first launch is fully confined and answers the question, and the
			// second is the one that can act on the answer. Only for a plugin
			// that asks for something, so the ordinary inner loop is one
			// launch as before. The report says what was allowed, because a
			// relaxation nobody is told about is the kind that surprises
			// somebody later.
			if len(client.Declared.Needs) > 0 {
				relaxed, err := host.OpenAllowing(cmd.Context(), binary, client.Declared.Needs)
				if err != nil {
					return devLoadError(err, "the plugin declares a credential location it "+
						"needs, and relaunching it with that location readable failed")
				}
				client = relaxed
			}
			if verr := registerDev(reg, client, cmd.ErrOrStderr()); verr != nil {
				return verr
			}

			if len(rest) == 0 {
				format, err := opts.format()
				if err != nil {
					return err
				}
				return cli.Render(cmd.OutOrStdout(), devReport(reg, client),
					renderOptions(cmd, format, opts.noColor))
			}

			// Run the requested command against a root that has this plugin
			// in it. A nested cobra execution rather than a bespoke dispatch,
			// so the flags, completion, confirmation prompts and exit codes
			// are the ones the author's users will get.
			//
			// With this command's context, which is the one a signal cancels
			// (WatchSignals). Execute alone gave the nested command a
			// background context nothing cancels, so a SIGTERM reached it
			// only as the forced exit after the grace — and `mcp serve`,
			// which owns its shutdown and so gets no grace, went on serving
			// until its standard input closed, where `rta mcp serve` stops at
			// once.
			root := NewRoot(reg, version)
			root.SetArgs(rest)
			root.SetOut(cmd.OutOrStdout())
			root.SetErr(cmd.ErrOrStderr())
			done := runningNested(root, rest)
			err = root.ExecuteContext(cmd.Context())
			done()
			return renderNested(cmd.ErrOrStderr(), root, rest, err)
		},
	}
	cmd.Flags().BoolVar(&keep, "keep", false, "leave the compiled binary in place and print where")
	return cmd
}

// registerDev puts the plugin plugin dev built into reg, in place of an
// installed copy of the same namespace when there is one, and says so on
// standard error.
//
// **The directory wins, for the run, and the run says it did.** A refusal
// here sent the author to rename a plugin that is theirs: the loop the docs
// teach ends in a `go build` onto $PATH and `rta plugin trust`, and the next
// edit-and-run met "namespace already registered" with a hint about a
// built-in or another plugin. The argument that exempts dev from trust
// decides this too — the author named a directory in the command they just
// typed, which is a stronger act than a digest in a file — and so does the
// first-party case, where the plugin being changed is the one installed. What
// the run does not do is hand the installed copy's standing to whatever it
// built: a pin, a grant and a trust approval name bytes, and these are not
// those, so the registry's origin is the new build's and the operator's
// section pinned to the installed digest is dropped from what a call reads
// (pluginconf.Resolver.Without). The installed process is left alone and
// serves nothing in this run.
//
// **Said, because a silent shadow is the failure mode of a shadow.** One line
// on standard error, whatever follows — with a command after `--` the only
// output is that command's — naming the copy that was not used.
//
// A built-in is refused as it always was, but with its own cause: the
// namespace is compiled into rta, so the hint that fits is the one about the
// name. Any other refusal is the declaration, which the plugin's own SDK
// validated before it served and this rta did not accept — a plugin built
// against a different rta than the one running it.
func registerDev(reg *registry.Registry, c *pluginhost.Client, stderr io.Writer) *view.Error {
	origin := c.Origin()
	origin.Dev = true
	displaced, err := reg.RegisterOver(c.Declared, origin, c.Refused...)
	switch {
	case errors.Is(err, registry.ErrBuiltIn):
		return view.Errorf("plugin.dev.register", "%v", err).
			WithHint("a built-in's namespace is never a plugin's, here or installed; " +
				"change Plugin().Name — `rta plugin list` shows the names in use")
	case err != nil:
		return view.Errorf("plugin.dev.register", "%v", err).
			WithHint("this rta refuses the declaration the plugin served — a plugin built " +
				"against a different rta than the one running it can be held to rules its " +
				"own SDK did not know; build it against this one")
	}
	if displaced.External() {
		// The bytes decide, as everywhere a pin is read: a build nobody has
		// edited since it was installed is the installed artifact, and what
		// was pinned to it is still its own.
		notice := fmt.Sprintf("rta: %s is also installed (%s, %s); this run uses the plugin built "+
			"from the directory instead", c.Declared.Name, displaced.Path, displaced.Short())
		if displaced.Digest != origin.Digest {
			SetPluginConfig(pluginConfig.Without(c.Declared.Name),
				pluginconf.InDevRun(pluginConfigProblem, c.Declared.Name, origin))
			// What stops applying is said, since nothing else would: the
			// section is dropped without a word, and a profile entry for the
			// installed copy is refused as a stale pin in a run that never
			// asked to change the pin. And what still applies, since it once
			// did not say: a credential in the environment, which goes only
			// where the command line aims the call (plugin.Inputs.HoldAmbient).
			notice += ", so a `plugins:` section and the profile entries pinned to the installed " +
				"copy do not apply to it, and credentials in the environment go only to a destination " +
				"named on the command line"
		}
		fmt.Fprintln(stderr, notice)
		return nil
	}
	// Nothing answered to the namespace when the file was resolved, so a
	// section the file gives it was set aside then as no plugin's, and a call
	// of this build that failed said so of the plugin that had just answered
	// (pluginconf.InDevRun). The section is not the build's either, and the
	// problem now says that. Nothing else changes: what Without takes away is
	// an installed copy's, and there is none.
	SetPluginConfig(pluginConfig, pluginconf.InDevRun(pluginConfigProblem, c.Declared.Name, origin))
	return nil
}

// renderNested draws a refusal the command plugin dev ran did not draw
// itself, in the format that command asked for, and marks it drawn.
//
// Left to main, it was drawn with the options of the root main ran, which is
// plugin dev's: a flag after `--` reaches only the nested root, so `rta
// plugin dev -- probe greet -o json` refused a missing argument, or a flag
// it does not know, with a pretty ERROR line where `rta probe greet -o json`
// answers in json. A capability's own failure was already drawn right,
// because runCapability draws it from the flags it parsed; this is the rest.
func renderNested(w io.Writer, root *cobra.Command, args []string, err error) error {
	var rendered RenderedError
	var verr *view.Error
	if err == nil || errors.As(err, &rendered) || !errors.As(err, &verr) {
		return err
	}
	if drawError(w, verr, renderOptionsFor(root, args)) != nil {
		return err
	}
	return Rendered(verr)
}

// devLoadError is a failed launch as plugin dev reports it: a refusal the
// host already coded passed on as itself, and anything else as
// plugin.dev.load, with a hint saying where such a failure usually comes
// from.
//
// A coded refusal names its own cause and its own fix — a TMPDIR too long
// for the plugin's socket, or one that cannot hold the socket's directory
// (pluginhost's socketDir) — and wrapping it replaced both: the code read as
// this plugin failing to load, and the hint sent the author looking for a
// panic in Plugin() or a declaration rta refuses, which is to say in their
// own code, for a problem in their environment.
func devLoadError(err error, hint string) error {
	var verr *view.Error
	if errors.As(err, &verr) {
		return verr
	}
	return view.Errorf("plugin.dev.load", "%v", err).WithHint(hint)
}

// buildPlugin compiles dir into a temporary binary.
func buildPlugin(ctx context.Context, dir string, keep bool, stderr io.Writer) (string, func(), error) {
	noop := func() {}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", noop, view.Errorf("plugin.dev.dir", "resolving %q: %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
		// And here, where it is a path that nothing is at.
		if shown := textclean.Address(dir); shown != dir {
			abs = shown
		}
		return "", noop, view.Errorf("plugin.dev.dir", "%s is not a Go module", abs).
			WithHint("run this from a plugin directory, or `rta plugin new <name>` to make one")
	}

	// The build and the run that follows are not held off a forced exit —
	// plugin dev may wait as long as it likes on a plugin that never reads
	// its context — and os.Exit skips a deferred removal, so an exit taken
	// during either left the directory and the binary in the temporary
	// directory for good. The exit removes them instead, as install's does
	// its staging: made, and the removal registered, under a brief hold of
	// their own so that no exit falls between the two, and unregistered only
	// after the command's own removal has run. Not with --keep, which asked
	// for the binary to outlive the run.
	release := shutdown.Hold()
	out, err := os.MkdirTemp("", "rta-plugin-dev-*")
	if err != nil {
		release()
		return "", noop, view.Errorf("plugin.dev.build", "%v", err)
	}
	remove := func() { _ = os.RemoveAll(out) }
	unregister := noop
	if !keep {
		unregister = shutdown.OnExit(remove)
	}
	release()
	// Named with the plugin prefix so anything reading the process list, or a
	// crash report, says what it is.
	binary := filepath.Join(out, pluginhost.BinaryName("dev"))

	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir = abs
	if combined, err := build.CombinedOutput(); err != nil {
		remove()
		unregister()
		// The compiler's own output, verbatim and unwrapped. An author
		// looking at a build failure wants the file and line, not rta's
		// opinion about it.
		return "", noop, view.Errorf("plugin.dev.build", "building %s failed:\n%s", abs,
			strings.TrimSpace(string(combined)))
	}
	// Said on standard error, whatever follows: with a command after `--`
	// the only output is that command's, and --keep promised to say where
	// the binary it keeps is. It said nothing, so the build was left in the
	// temporary directory under a name nobody was told.
	if keep {
		fmt.Fprintln(stderr, "rta: --keep left the plugin build at", binary)
		return binary, noop, nil
	}
	return binary, func() { remove(); unregister() }, nil
}

// devReport is what an author sees when they run `rta plugin dev` with no
// command: everything rta now believes about their plugin.
//
// It is the declaration as *rta decoded it*, not as the source reads. That
// distinction is the whole value: a field rta did not understand, a summary
// that got refused, a capability whose safety class is not what the author
// thought are all invisible in the source and obvious here.
func devReport(reg *registry.Registry, c *pluginhost.Client) view.View {
	p := c.Declared
	pairs := []view.Pair{
		{Key: "name", Value: p.Name, Status: view.GradePlain},
		{Key: "summary", Value: p.Summary, Status: view.GradePlain},
		{Key: "binary", Value: c.Identity.Path + " (" + c.Identity.Short() + ")"},
		{Key: "confinement", Value: confinementLine(p.Needs...)},
	}
	// What this run allowed that an installed copy would not get for free.
	// An author who never sees this line learns the difference the first time
	// somebody installs their plugin and it stops working.
	if len(p.Needs) > 0 {
		pairs = append(pairs, view.Pair{Key: "credentials",
			Value: needNames(p.Needs) + " — readable here because you compiled it. " +
				"Installed, it needs `rta plugin access add " + p.Name + "`"})
	}
	if len(p.Runs) > 0 {
		line, _ := programsHere(p, pluginConfig.For(p.Name))
		pairs = append(pairs, view.Pair{Key: "runs", Value: line})
	}
	if p.Version != "" {
		pairs = append(pairs, view.Pair{Key: "version", Value: p.Version})
	}
	// Which capability the dashboard picks is a consequence of safety
	// classes, defaults, NoPreview and declaration order all at once, so it
	// is invisible in the source and worth stating outright — an author who
	// wanted a different one learns here that `<plugin>.overview` is how to
	// say so.
	//
	// Said to the author and not to the operator the reasons were written for:
	// what the line leaves them able to do is the point of it. A tile picked by
	// declaration order is a result nobody asked for, and the line read as one
	// they had.
	overview := p.Name + ".overview"
	if id, ok := tui.TileFor(reg, p); ok {
		tile := id + " — yours, by its name"
		if id != overview {
			tile = id + " — picked automatically, the first that runs unattended; declare " +
				overview + " to choose"
		}
		pairs = append(pairs, view.Pair{Key: "dashboard tile", Value: tile})
	} else {
		pairs = append(pairs, view.Pair{Key: "dashboard tile",
			Value: "none — " + tui.NoTileReason(p) + "; declare " + overview + ", answerable from " +
				"its defaults, to give the dashboard one"})
	}

	caps := view.Table{Columns: []view.Column{
		{Name: "Capability"},
		{Name: "Safety", Kind: view.KindStatus},
		{Name: "CLI"},
		{Name: "Agents"},
	}}
	for _, cap := range p.Capabilities {
		caps.Add(view.Plain(cap.ID), view.Plain(string(cap.Safety)), view.Plain(cliForm(cap)), view.Plain(agentReach(reg, cap)))
	}
	caps.Total = len(caps.Rows)

	sections := []view.Section{
		{ID: "plugin", Title: "plugin", View: view.KeyValue{Pairs: pairs}},
		{ID: "capabilities", Title: "capabilities", View: caps},
	}

	warnings := refusedWarnings(c.Refused)
	for _, c := range p.Capabilities {
		warnings = append(warnings, agentSurfaceNotes(c)...)
	}
	return view.Sections{Items: sections, Warnings: warnings}
}

// agentSurfaceNotes are the two things a valid declaration can leave poor for
// an agent that nothing else tells its author: a credential the agent is asked
// to fill, and an input it is offered with no Help to read. The same two the
// conformance suite notes (sdktest), asked of the declaration as rta decoded
// it. Advisory, since the page they sit beside is whole and the plugin loads.
func agentSurfaceNotes(c plugin.Capability) []view.Error {
	var notes []view.Error
	if fields := c.AgentSecretInputs(); len(fields) > 0 {
		note := view.Errorf("plugin.dev.credential",
			"%s asks an agent for a credential (%s): a Secret that is not Local is an argument the model puts "+
				"in its tool call, and so holds in its context", c.ID, quotedInputs(fields)).
			WithHint("declare it Local: true, EnvFallback: true so the operator supplies it; leave it as it " +
				"is only when the agent is the one that has the value, as for one to store")
		note.Advisory = true
		notes = append(notes, *note)
	}
	if fields := c.AgentInputsWithoutHelp(); len(fields) > 0 {
		note := view.Errorf("plugin.dev.help",
			"%s gives an agent no description of %s: its Help is empty", c.ID, quotedInputs(fields)).
			WithHint("say in Help what the value means: it is the one sentence an agent reads about an input")
		note.Advisory = true
		notes = append(notes, *note)
	}
	return notes
}

func quotedInputs(fields []plugin.Field) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = strconv.Quote(f.Name)
	}
	return strings.Join(names, ", ")
}

// agentReach says what it takes for an MCP caller to reach a capability,
// which is the part authors most often get wrong — Safety is a claim about
// blast radius and it is easy to write Read for something that reveals a
// secret.
func agentReach(_ *registry.Registry, c plugin.Capability) string {
	switch toolcall.NeedOf(c, nil) {
	case toolcall.NeverAgents:
		// The second kind of "no" is the author's to notice and nobody else's: the
		// tool is listed to every agent and every call is refused, so "yes, by
		// default" read as a capability an agent can use.
		if f, stuck := c.OperatorOnlyInput(); stuck && !c.HumanOnly {
			return "no — " + needsAPerson(f)
		}
		return "no — for the person at the terminal, never an agent"
	case toolcall.NeedsGrant:
		return "with a grant a person issues"
	}
	if plugin.Profilable(c) {
		// A read is free on the base connection only: a call naming a
		// profile needs a grant whatever its class (grant.Required), and a
		// tool whose area has a profile requires the call to name one. "yes,
		// by default" read as a capability an agent keeps once the operator
		// has configured the service, which is how one is nearly always used.
		return "yes, until a profile names its connection — then with a grant for that profile"
	}
	return "yes, by default"
}

// confinementLine describes the sandbox a plugin is actually running under.
//
// `allowed` is what this particular run released, so the count is this run's
// and not the machine's. The two differ in dev mode, and a report that said
// "10 denied read" directly above a line explaining that one of them is
// readable would be contradicting itself on the same screen — the sort of
// small dishonesty that teaches people to stop reading the number.
func confinementLine(allowed ...plugin.Need) string {
	if strict, _, err := pluginhost.Strict(); !pluginhost.Confined() && strict && err == nil {
		return "strict: the system, a temporary directory of its own, its own binary, the tools on its PATH " +
			"outside the home directory and the credential locations it was granted"
	}
	if !pluginhost.Confined() {
		return "none on this platform — see `rta doctor`"
	}
	d, err := pluginhost.ResolveAllowing(allowed, nil)
	if err != nil {
		return "unavailable: " + err.Error()
	}
	return sandboxedLine(d)
}

// sandboxedLine is confinementLine for a platform that confines, over the
// deny set this run resolved.
func sandboxedLine(d pluginhost.DenySet) string {
	return fmt.Sprintf("sandboxed: %s denied read+write, %d denied read (`rta doctor` lists them)",
		format.Count(len(d.NoAccess)+len(d.NoSignIn), "path", "paths"), len(d.NoRead))
}

// addPaths is `access add <name> --path` with no location: the paths named for
// the plugin to read under strict confinement, and nothing it declares.
func addPaths(cmd *cobra.Command, opts *globalOpts, format cli.Format, c *pluginhost.Client, named []string) error {
	if verr := recordPaths(opts, c, named); verr != nil {
		return verr
	}
	label, next := "access added", "it applies on your next `rta` command — the plugin is relaunched able to read it"
	if opts.dryRun {
		label, next = "would add access", "run without --dry-run to actually add it"
	}
	pairs := append([]view.Pair{{Key: label, Value: c.Declared.Name}, {Key: "digest", Value: c.Identity.Digest}},
		pathPairs(c, named)...)
	pairs = append(pairs, view.Pair{Key: "next", Value: next})
	return cli.Render(cmd.OutOrStdout(), view.KeyValue{Pairs: pairs}, renderOptions(cmd, format, opts.noColor))
}

// recordPaths checks each path named for c and adds it to those it may read,
// unless this is a dry run.
func recordPaths(opts *globalOpts, c *pluginhost.Client, named []string) *view.Error {
	had := plugintrust.Load().Paths(c.Identity.Digest)
	union := slices.Clone(had)
	for _, raw := range named {
		p, verr := pluginhost.CheckPath(raw)
		if verr != nil {
			return verr
		}
		if !slices.Contains(union, p) {
			union = append(union, p)
		}
	}
	if opts.dryRun {
		return nil
	}
	return plugintrust.AllowPaths(c.Identity.Digest, union)
}

// pathPairs is the receipt's lines for the paths named for c: each it may read
// now, and on a platform that does not confine strictly, what they change there.
func pathPairs(c *pluginhost.Client, named []string) []view.Pair {
	if len(named) == 0 {
		return nil
	}
	var pairs []view.Pair
	for _, raw := range named {
		if p, verr := pluginhost.CheckPath(raw); verr == nil {
			pairs = append(pairs, view.Pair{Key: "may read", Value: p + " (under confine: strict)"})
		}
	}
	if strict, _, err := pluginhost.Strict(); err != nil || !strict {
		pairs = append(pairs, view.Pair{Key: "here", Value: "a path matters where `confine: strict` confines " +
			c.Declared.Name + ", which is not here: " + strictElsewhere()})
	}
	return pairs
}

// strictElsewhere says why a path named here changes nothing on this run.
func strictElsewhere() string {
	if pluginhost.Confined() {
		return "this platform confines plugins with a deny list, which already lets them read everything but " +
			"rta's own state and the credential locations"
	}
	return "the configuration leaves `confine` unset, so plugins already read it"
}

// removePaths is `access rm <name> --path`: the paths named taken back, or
// every one when none is.
func removePaths(cmd *cobra.Command, opts *globalOpts, format cli.Format, c *pluginhost.Client, named []string) error {
	had := plugintrust.Load().Paths(c.Identity.Digest)
	if len(had) == 0 {
		return view.Errorf("plugin.access.empty", "%s has no path named for it to read", c.Declared.Name).
			WithHint("nothing to take back")
	}
	gone, kept := had, []string(nil)
	if len(named) > 0 {
		gone, kept = nil, nil
		want := make([]string, 0, len(named))
		for _, raw := range named {
			p := filepath.Clean(plugin.ExpandHome(raw))
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			if !slices.Contains(had, p) {
				return view.Errorf("plugin.access.unheld", "%s has no access to %s", c.Declared.Name, p).
					WithHint("the paths named for it: " + strings.Join(had, ", ")).WithInput("path")
			}
			want = append(want, p)
		}
		for _, h := range had {
			if slices.Contains(want, h) {
				gone = append(gone, h)
			} else {
				kept = append(kept, h)
			}
		}
	}
	label, next := "access removed", accessRemovedNext
	if opts.dryRun {
		label, next = "would remove access", "run without --dry-run to actually remove it"
	} else if verr := plugintrust.AllowPaths(c.Identity.Digest, kept); verr != nil {
		return verr
	}
	pairs := []view.Pair{{Key: label, Value: c.Declared.Name}, {Key: "digest", Value: c.Identity.Digest}}
	for _, p := range gone {
		pairs = append(pairs, view.Pair{Key: "no longer reads", Value: p})
	}
	for _, p := range kept {
		pairs = append(pairs, view.Pair{Key: "still reads", Value: p})
	}
	pairs = append(pairs, view.Pair{Key: "next", Value: next})
	return cli.Render(cmd.OutOrStdout(), view.KeyValue{Pairs: pairs}, renderOptions(cmd, format, opts.noColor))
}

// dashIfNone is s, or a dash for an empty cell that would otherwise read as
// one nobody filled in.
func dashIfNone(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
