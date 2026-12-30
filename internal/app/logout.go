package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newLogoutCommand implements `rta logout`, which takes back what `rta login` turned on.
//
// It signs nobody out of anything: the login is gh's or glab's, and other tools act with
// it. The word promises more than that, so the answer says that the program stays signed
// in, and names the profiles that go on acting with its login.
func newLogoutCommand(opts *globalOpts) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "logout <plugin> | --all",
		Short: "Stop acting with the login gh or glab holds",
		Long: "Takes back what `rta login` turned on: your own calls of the plugin no longer act with\n" +
			"its program's login, and see what anybody sees. --host takes back one server's alone,\n" +
			"and --all every plugin's.\n\n" +
			"gh and glab stay signed in, since the login is theirs and not rta's. A profile that names\n" +
			"`login:gh` or `login:glab` states it for itself and goes on acting with it: the answer\n" +
			"names each one, with the command that ends it.",
		Example: "  rta logout github\n" +
			"  rta logout gitlab --host gitlab.example.com\n" +
			"  rta logout --all",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeLoginPlugins,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			renderOpts := renderOptions(cmd, format, opts.noColor)
			ns, verr := bulkScope(cmd, args, all, "core.logout.scope", "log out of", "github")
			if verr != nil {
				return refuse(cmd, verr, renderOpts)
			}
			host := strings.TrimSpace(mustString(cmd, "host"))
			if cmd.Flags().Changed("host") && host == "" {
				return refuse(cmd, notAServer("rta logout "+cmp.Or(ns, "--all"), host), renderOpts)
			}
			v, verr := logout(ns, host, opts.dryRun)
			if verr != nil {
				return refuse(cmd, verr, renderOpts)
			}
			return cli.Render(cmd.OutOrStdout(), v, renderOpts)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "log out of every plugin that acts with a login")
	cmd.Flags().String("host", "", "take back the login on this `server` alone: git.example.com, git.example.com:8443")
	completeFlag(cmd, "host", completeAgreedServers)
	return cmd
}

// logout takes back the login of the plugin ns, or of every one when it is "": host's
// alone, or every server's when that is "".
//
// Every line that names the plugin, whichever build it is pinned to, and with neither the
// plugin nor the program asked anything: the reason to take a login back is as often that
// one of them is gone or is not what it was.
func logout(ns, host string, dryRun bool) (view.View, *view.Error) {
	var (
		gone map[string][]string
		used []view.Pair
	)
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		gone, used = map[string][]string{}, stillActWith(cfg, ns)
		for heading, servers := range cfg.Logins {
			of := config.PluginNamespace(heading)
			if ns != "" && of != ns {
				continue
			}
			kept := make([]string, 0, len(servers))
			for _, server := range servers {
				if host == "" || sameServer(of, server, host) {
					gone[of] = append(gone[of], server)
					continue
				}
				kept = append(kept, server)
			}
			if len(kept) == 0 {
				delete(cfg.Logins, heading)
				continue
			}
			cfg.Logins[heading] = kept
		}
		return cfg, len(gone) > 0 && !dryRun
	}); err != nil {
		return nil, view.AsError(err, "core.config.write")
	}
	if len(gone) == 0 {
		if verr := namesNoLogin(ns, host); verr != nil {
			return nil, verr
		}
		what := textclean.Address(strings.TrimSpace(ns + " " + host))
		return view.KeyValue{Pairs: append([]view.Pair{{Key: "unchanged",
			Value: "no line of logins: names " + cmp.Or(what, "a server") + " — nothing written"}}, used...)}, nil
	}
	return view.KeyValue{Pairs: append(takenBack(gone, dryRun), used...)}, nil
}

// sameServer is whether an entry of ns's line and what a person typed name one server: as
// they are written, or by the name both come to, which is the one `rta login` lists.
func sameServer(ns, entry, typed string) bool {
	if entry == typed {
		return true
	}
	stated, ok := login.Server(ns, "https://"+entry)
	named, known := login.Server(ns, "https://"+typed)
	return ok && known && stated == named
}

// namesNoLogin refuses what can be about no login at all, once no line is about it either:
// "unchanged" for a misspelled plugin reads as one that is signed out.
func namesNoLogin(ns, host string) *view.Error {
	plugins := plugin.LoginPlugins()
	if ns != "" {
		if program, _ := plugin.LoginProgram(ns); program == "" {
			return noLoginProgram(ns)
		}
		plugins = []string{ns}
	}
	isServer := func(of string) bool {
		_, ok := login.Server(of, "https://"+host)
		return ok
	}
	if host != "" && !slices.ContainsFunc(plugins, isServer) {
		return notAServer("rta logout "+cmp.Or(ns, "--all"), host)
	}
	return nil
}

// takenBack is the answer for the servers gone from each plugin's lines.
func takenBack(gone map[string][]string, dryRun bool) []view.Pair {
	plugins, programs := make([]string, 0, len(gone)), make([]view.Pair, 0, len(gone))
	for _, ns := range slices.Sorted(maps.Keys(gone)) {
		servers := slices.Compact(slices.Sorted(slices.Values(gone[ns])))
		for i, server := range servers {
			servers[i] = textclean.Setting(server)
		}
		plugins = append(plugins, textclean.Address(ns)+" on "+strings.Join(servers, ", "))
		if program, _ := plugin.LoginProgram(ns); program != "" {
			programs = append(programs, view.Pair{Key: program, Value: "stays signed in"})
		}
	}
	key, now := "taken back", "your calls there no longer act with a login"
	if dryRun {
		key, now = "would take back", "your calls there would no longer act with a login"
	}
	return append([]view.Pair{{Key: key, Value: strings.Join(plugins, "; ")}, {Key: "now", Value: now}}, programs...)
}

// stillActWith is the profiles that name the login of ns's program, or of any when ns is
// "", as a row of its own. Theirs is a line of the profile and not of logins:, and whoever
// holds a grant for one goes on acting as the person who has just logged out.
func stillActWith(cfg config.Config, ns string) []view.Pair {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Profiles)) {
		for _, key := range cfg.Profiles[name].PluginKeys() {
			of, instance, _ := config.SplitKey(key)
			if ns != "" && of != ns {
				continue
			}
			for _, ref := range cfg.Profiles[name].Plugins[key].SecretRefs() {
				if program, _ := plugin.LoginProgram(of); ref.Scheme != "login" || ref.Ref != program {
					continue
				}
				if instance != "" {
					of += "/" + instance
				}
				out = append(out, "the profile "+textclean.Address(name)+", until `rta profile rm "+
					textclean.Address(name)+" --plugin "+textclean.Address(of)+"`")
				break
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []view.Pair{{Key: "still used by", Value: strings.Join(out, "; ")}}
}

// completeAgreedServers is the servers there is a login to take back on.
func completeAgreedServers(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	cfg, err := config.Load()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for heading, servers := range cfg.Logins {
		if len(args) > 0 && config.PluginNamespace(heading) != args[0] {
			continue
		}
		for _, server := range servers {
			if shown := textclean.Setting(server); !slices.Contains(out, shown) {
				out = append(out, shown)
			}
		}
	}
	slices.Sort(out)
	return out, cobra.ShellCompDirectiveNoFileComp
}
