package app

import (
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// configRepinCommand is `rta profile repin` for the `plugins:` section. An
// upgrade rewrites the plugin's digest, the section pinned to the old one stops
// applying, and every call of the plugin is refused until it names the new one
// (pluginconf.Resolver.Withheld). `rta config set plugins.<ns>.<key>` writes
// under the installed pin already, one key at a time, and left the old heading
// and the rest of its keys behind it; this moves the whole section in one
// command, every key under it as it was, and the line of `logins:` pinned to the
// same build with it: what was agreed of one build is what an upgrade leaves behind.
func configRepinCommand(render renderFn, opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "repin",
		Annotations: outputExempt(),
		Short:       "Point a plugin's section at the build that is installed",
		Long: "Trust binds to a digest, never to a name or a version, so after `rta plugin upgrade`\n" +
			"the plugins: section pinned to the old build no longer applies, and rta refuses the\n" +
			"plugin's calls until it names the installed one rather than run them without it.\n\n" +
			"This rewrites the section's heading to the digest that is installed right now and\n" +
			"keeps every key under it, in the file it is in. A heading with no pin, or one too\n" +
			"short to trust, is pinned the same way. So is the plugin's line of logins:, with the\n" +
			"servers it names.",
		Example: "  rta plugin upgrade pg\n" +
			"  rta config repin --plugin pg",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v, verr := runConfigRepin(strings.TrimSpace(mustString(cmd, "plugin")), opts.dryRun)
			return render(cmd, v, verr)
		},
	}
	cmd.Flags().String("plugin", "", "the plugin whose section to repin — `pg`")
	_ = cmd.MarkFlagRequired("plugin")
	completeFlag(cmd, "plugin", completeInstalledPlugins)
	return cmd
}

// runConfigRepin is `rta config repin`.
func runConfigRepin(ns string, dryRun bool) (view.View, *view.Error) {
	if !config.TrustedPath() {
		return nil, view.Errorf("core.config.untrusted",
			"the plugins: sections of %s are not honoured, so repinning one there would do nothing", config.Path()).
			WithHint("set $RTA_CONFIG to the file you mean — a config file found in the working " +
				"directory could belong to a repository you cloned, so its sections are ignored")
	}
	if ns == "" {
		return nil, view.Errorf("core.config.repin.noplugin", "name the plugin whose section to repin").
			WithHint("`--plugin pg`")
	}
	// One section a plugin, for every instance of it: an instance is a profile's
	// idea, and a pin is the heading's, which `--plugin` does not take.
	if cut := strings.IndexAny(ns, "/@"); cut >= 0 {
		name := ns[:cut]
		if name == "" {
			name = "pg"
		}
		return nil, view.Errorf("core.config.repin.plugin",
			"%q is not a plugin's name: a plugins: section is one for each plugin, under its name", ns).
			WithHint("`--plugin " + name + "`")
	}
	o, refused := repinOrigin(ns, "config", "rta config repin --plugin "+ns)
	if refused != nil {
		return nil, refused
	}
	heading := ns + "@" + o.Short()

	var (
		moves []repinned
		stuck []*view.Error
	)
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		moves, stuck = nil, nil
		for _, block := range []repinned{
			{block: "plugins", headings: slices.Collect(maps.Keys(cfg.Plugins))},
			{block: "logins", headings: slices.Collect(maps.Keys(cfg.Logins))},
		} {
			named := slices.DeleteFunc(block.headings, func(h string) bool { return config.PluginNamespace(h) != ns })
			sort.Strings(named)
			if len(named) > 1 {
				// Which section's keys survive is the operator's answer to give, as
				// profile repin's collision says of two entries under one label: the
				// rename would put one heading on top of the other, and the old pin an
				// upgrade left beside a new one is the usual way to have both. Two
				// lines of a login are the same question: which servers were agreed to.
				kind, its := "sections", "keys"
				if block.block == "logins" {
					kind, its = "lines", "servers"
				}
				// The other block is moved all the same: the hint of a login names this
				// command, and a leftover section is no part of what it is about.
				stuck = append(stuck, view.Errorf("core.config.repin.collision",
					"%s: holds %d %s for %q — %s — and repinning would fold one onto another",
					block.block, len(named), kind, ns, strings.Join(named, ", ")).
					WithHint("keep the one whose "+its+" you want by removing the others from "+
						config.Where(block.block, named[0])+", then repin"))
				continue
			}
			if len(named) == 1 {
				moves = append(moves, repinned{block: block.block, from: named[0]})
			}
		}
		changed := false
		for _, m := range moves {
			if m.from == heading || dryRun {
				continue
			}
			changed = true
			if m.block == "logins" {
				cfg.Logins[heading] = cfg.Logins[m.from]
				delete(cfg.Logins, m.from)
				continue
			}
			cfg.Plugins[heading] = cfg.Plugins[m.from]
			delete(cfg.Plugins, m.from)
		}
		return cfg, changed
	}); err != nil {
		return nil, view.AsError(err, "core.config.write")
	}
	// A refusal where nothing else is left to move, which is where the command does not do
	// what it was asked for.
	if len(stuck) > 0 && !slices.ContainsFunc(moves, func(m repinned) bool { return m.from != heading }) {
		return nil, stuck[0].WithHint(stuck[0].Hint + " — nothing was written")
	}
	if len(moves) == 0 {
		return view.KeyValue{Pairs: []view.Pair{{Key: "unchanged",
			Value: ns + " has no plugins: section and no line of logins: — nothing written"}}}, nil
	}
	var pairs []view.Pair
	for _, m := range moves {
		stated := heading
		switch {
		case m.from == heading:
			pairs = append(pairs, view.Pair{Key: "unchanged", Value: m.block + "." + heading +
				" names the installed build — nothing written to " + config.Where(m.block, heading)})
		case dryRun:
			stated = m.from
			pairs = append(pairs, view.Pair{Key: "would write",
				Value: m.block + "." + m.from + " repinned to " + heading + " in " + config.Where(m.block, m.from)})
		default:
			pairs = append(pairs, view.Pair{Key: "wrote",
				Value: m.block + "." + m.from + " repinned to " + heading + " in " + config.Where(m.block, heading)})
		}
		if m.block == "plugins" {
			pairs = append(pairs, repinUnreadPairs(ns, stated, heading)...)
		}
	}
	for _, s := range stuck {
		pairs = append(pairs, view.Pair{Key: "not moved", Value: s.Message + "; " + s.Hint, Status: view.GradeWarn})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// repinned is a block of the file that names a plugin by its artifact, and the
// heading in it that a repin moves.
type repinned struct {
	block    string
	from     string
	headings []string
}

// repinUnreadPairs is what a repin says of the keys the section stated under
// stated, now or about to be under heading, that the installed build does not
// read: each stops the plugin's calls until it is fixed, which a repin, the
// first thing run after an upgrade, is where to learn. The repin is written
// all the same, since the section pinned to the old build stopped them too.
func repinUnreadPairs(ns, stated, heading string) []view.Pair {
	declared, ok := installed.(profile.Declared)
	if !ok {
		return nil
	}
	var build plugin.Plugin
	for _, p := range declared.Plugins() {
		if p.Name == ns {
			build = p
		}
	}
	cfg, err := config.Load()
	if err != nil || cfg.Plugins[stated] == nil {
		return nil
	}
	only := config.Config{Plugins: map[string]map[string]any{heading: cfg.Plugins[stated]}}
	var pairs []view.Pair
	for _, u := range unreadKeysFor(only, ns, pluginconf.ReadersOf(build), installed.RefusedBy(ns), build.Renamed) {
		pairs = append(pairs, view.Pair{Key: "not read", Value: u.sentence("the installed "+ns, "does not read")})
	}
	if len(pairs) > 0 {
		pairs = append(pairs, view.Pair{Key: "until fixed",
			Value: ns + "'s calls are refused while the section states a key it does not read"})
	}
	return pairs
}
