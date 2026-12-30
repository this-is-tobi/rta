package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newLoginCommand implements `rta login`: the one step between a machine where gh is
// signed in and calls that act as that person.
//
// **It asks, although typing it is a deliberate act already.** What a yes gives is not in
// the command: the login is as wide as whoever signed in made it, and deleting a package
// is often part of it. So what it may do is on the screen before the question, and there
// is no line in the file until somebody has answered.
//
// It writes no credential, because it holds none. The token is asked for once here to
// know that there is one, and dropped.
func newLoginCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "login [plugin]",
		Short: "Act with the login gh or glab already holds",
		Long: "With a plugin's name, says who its program is signed in as, on which server and what\n" +
			"that login may do, asks, and writes one line under logins: in the config. From then\n" +
			"on your own calls to that server act with it, on the command line and in the TUI. The\n" +
			"program is asked for the token at each call, and rta keeps it nowhere.\n\n" +
			"The github plugin acts with gh's login and the gitlab plugin with glab's. --host names\n" +
			"another server than the one the plugin is configured with.\n\n" +
			"With no arguments, lists the two, who is signed in and what is used. --off takes the\n" +
			"login back, and leaves gh and glab signed in.\n\n" +
			"An agent gets none of this. What it acts with is a profile you write\n" +
			"(`rta profile set work --plugin github --secret token=login:gh`) and a grant for that\n" +
			"profile.",
		Example: "  rta login\n" +
			"  rta login github\n" +
			"  rta login gitlab --host gitlab.example.com\n" +
			"  rta login github --off",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeLoginPlugins,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			renderOpts := renderOptions(cmd, format, opts.noColor)
			off, host := mustBool(cmd, "off"), strings.TrimSpace(mustString(cmd, "host"))
			var (
				v    view.View
				verr *view.Error
			)
			switch {
			case len(args) == 0 && (off || cmd.Flags().Changed("host")):
				verr = view.Errorf("core.login.which", "no plugin was named").
					WithHint("say whose login it is about: `rta login github --off`, `rta login gitlab --host <server>`")
			case len(args) == 0:
				v, verr = loginList(cmd.Context(), opts)
			case off:
				v, verr = loginOff(args[0], host, opts.dryRun)
			case cmd.Flags().Changed("host") && host == "":
				verr = notAServer(args[0], host)
			default:
				v, verr = loginOn(cmd, args[0], host, opts)
				if verr != nil && verr.Code == codeDeclined {
					return declinedConfirmation(cmd.ErrOrStderr())
				}
			}
			if verr != nil {
				return refuse(cmd, verr, renderOpts)
			}
			return cli.Render(cmd.OutOrStdout(), v, renderOpts)
		},
	}
	cmd.Flags().String("host", "", "the `server` the login is for, as in an https:// address: git.example.com, git.example.com:8443")
	cmd.Flags().Bool("off", false, "take the login back: the plugin's calls no longer act with it")
	completeFlag(cmd, "host", completeLoginHosts)
	return cmd
}

// codeDeclined is an answer that was not a yes, which declinedConfirmation says and ends.
const codeDeclined = "core.login.declined"

// loginList is the plugins that can act with a program's login, one row for each server:
// the one the plugin is configured with, and those a line of the config names.
func loginList(ctx context.Context, opts *globalOpts) (view.View, *view.Error) {
	cfg, err := opts.loadedConfig()
	if err != nil {
		return nil, view.AsError(err, "core.login.config")
	}
	logins, _ := pluginconf.ResolveLogins(cfg, installed)
	t := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Program"}, {Name: "Server"}, {Name: "Signed In"}, {Name: "Used"}}}
	add := func(cells ...string) {
		row := make([]view.Cell, len(cells))
		for i, c := range cells {
			row[i] = view.Plain(c)
		}
		t.Add(row...)
	}
	for _, ns := range plugin.LoginPlugins() {
		program, _ := plugin.LoginProgram(ns)
		if _, known := installed.Origin(ns); !known {
			add(ns, program, "", "", "the plugin is not installed")
			continue
		}
		servers := slices.Concat(logins.Agreed(ns), logins.Unapplied(ns))
		// With its section left out the plugin's own default would be listed, which is
		// not the server it is configured with.
		if p, withheld := pluginConfig.Withheld(ns); withheld {
			add(ns, program, "", "", "`"+p.Heading()+"`: its settings do not apply — "+p.Hint)
		} else if server, ok := loginServer(ns); ok && !slices.Contains(servers, server) {
			servers = append(servers, server)
		}
		slices.Sort(servers)
		for _, server := range servers {
			used := "not used"
			if slices.Contains(logins.Agreed(ns), server) {
				used = "for your calls"
			} else if p, withheld := logins.Withheld(ns, server); withheld {
				used = "not applied: " + p.Hint
			}
			add(ns, program, server, signedInAs(ctx, ns, server), used)
		}
	}
	t.Total = len(t.Rows)
	return t, nil
}

// signedInAs is who namespace's program is signed in to server as, in a few words.
func signedInAs(ctx context.Context, ns, server string) string {
	if _, verr := login.Token(ctx, ns, server); verr != nil {
		if verr.Code == "core.login.signedout" {
			return "signed out"
		}
		return verr.Message
	}
	if who := login.Who(ctx, ns, server); who != "" {
		return who
	}
	return "signed in"
}

// loginServer is the server ns's calls go to when nobody types an address, false where no
// login can be for it.
func loginServer(ns string) (string, bool) {
	for _, c := range installed.Capabilities() {
		if plugin.Namespace(c.ID) != ns {
			continue
		}
		if server, ok := login.ServerOf(c, plugin.Resolve(c, plugin.Inputs{Config: PluginConfig(c)})); ok {
			return server, true
		}
	}
	return "", false
}

func notAServer(ns, host string) *view.Error {
	if host == "" {
		return view.Errorf("core.login.host", "no server was named").
			WithHint("write it as it stands in an https:// address: `rta login " + ns + " --host git.example.com`")
	}
	return view.Errorf("core.login.host", "%q is not a server a login can be for", textclean.Address(host)).
		WithHint("write its name as it stands in an https:// address, with its port when it has one and nothing else: " +
			"git.example.com, git.example.com:8443")
}

// loginOn agrees to the login of ns's program on host, the configured server when it is
// "", once a person has seen what that gives.
func loginOn(cmd *cobra.Command, ns, host string, opts *globalOpts) (view.View, *view.Error) {
	ctx := cmd.Context()
	program, _ := plugin.LoginProgram(ns)
	if program == "" {
		return nil, view.Errorf("core.login.unknown", "rta knows no program whose login %q could act with", textclean.Address(ns)).
			WithHint("`rta login` lists the plugins that can; any other takes a token of its own through a profile")
	}
	o, verr := loginOrigin(ns)
	if verr != nil {
		return nil, verr
	}
	server, ok := loginServer(ns)
	switch p, withheld := pluginConfig.Withheld(ns); {
	case host != "":
		if server, ok = login.Server(ns, "https://"+host); !ok || strings.Contains(host, "/") {
			return nil, notAServer(ns, host)
		}
	case withheld:
		// The server is in a section that does not apply, and what answers without it is
		// the plugin's own default: a server the person did not configure, in a question
		// that names it as if they had.
		return nil, p.Refusal()
	case !ok:
		return nil, view.Errorf("core.login.host", "the address %s is configured with is not one a login can be for", ns).
			WithHint("it is https://<host> with the path the API is under; --host names another server")
	}
	cfg, err := opts.loadedConfig()
	if err != nil {
		return nil, view.AsError(err, "core.login.config")
	}
	heading := loginHeading(cfg, ns, o)
	line, agreed, verr := agreeTo(cfg, heading, server)
	if verr != nil {
		return nil, verr
	}
	if _, verr := login.Token(ctx, ns, server); verr != nil {
		return nil, verr
	}
	if agreed {
		return view.KeyValue{Pairs: []view.Pair{{Key: "unchanged", Value: "your calls of " + ns + " to " + server + " act with " +
			program + "'s login already"}}}, nil
	}

	pairs := loginPairs(ctx, ns, program, server)
	writes := func(key string) view.Pair {
		return view.Pair{Key: key, Value: "logins." + heading + ": " + strings.Join(line, ", ") + " in " + config.Where("logins", heading)}
	}
	back := view.Pair{Key: "to take it back", Value: "`rta login " + ns + " --off`"}
	if opts.dryRun {
		return view.KeyValue{Pairs: append(pairs, writes("would write"), back)}, nil
	}
	if !opts.yes {
		if !confirmTerminal() {
			return nil, view.Errorf(CodeConfirmRequired, "acting with %s's login on %s asks a person first, and there is no terminal to ask at",
				program, server).
				WithHint("`rta login " + ns + " --dry-run` says what it gives, and --yes answers for a script")
		}
		w := cmd.ErrOrStderr()
		_ = cli.Render(w, view.KeyValue{Pairs: append(slices.Clone(pairs), writes("writes"))}, questionOptions(cmd, opts.noColor))
		if !askYes(ctx, w, "Let your calls of "+ns+" to "+server+" act with "+program+"'s login? [y/N] ") {
			return nil, view.Errorf(codeDeclined, "not confirmed")
		}
	}
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		// The file as it is now, which the question may have stood over for a while.
		heading = loginHeading(cfg, ns, o)
		if line, agreed, verr = agreeTo(cfg, heading, server); verr != nil || agreed {
			return cfg, false
		}
		if cfg.Logins == nil {
			cfg.Logins = map[string][]string{}
		}
		cfg.Logins[heading] = line
		return cfg, true
	}); err != nil {
		return nil, view.AsError(err, "core.config.write")
	}
	if verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: append(pairs, writes("wrote"), back)}, nil
}

// loginOrigin is the installed build of ns, for the line to be pinned to.
func loginOrigin(ns string) (registry.Origin, *view.Error) {
	o, known := installed.Origin(ns)
	if !known {
		hint := "`rta plugin install " + ns + "` installs it"
		if a, ok := installed.(interface{ MissingHint(string) string }); ok {
			if advice := a.MissingHint(ns); advice != "" {
				hint = advice
			}
		}
		return o, view.Errorf("core.login.plugin", "the plugin %s is not installed", ns).WithHint(hint)
	}
	if o.Dev {
		return o, view.Errorf("core.login.plugin", "%s is a build that `rta plugin dev` runs, and a login is agreed for an installed one", ns).
			WithHint(o.Which(ns))
	}
	return o, nil
}

// loginHeading is the heading the installed build of ns has in cfg, or gets. A line pinned
// to a longer start of its digest is that build's, as a call takes it (pluginconf), and a
// second line beside it would be of one build twice.
func loginHeading(cfg config.Config, ns string, o registry.Origin) string {
	if !o.External() {
		return ns
	}
	for _, stated := range slices.Sorted(maps.Keys(cfg.Logins)) {
		if of, pin, _ := strings.Cut(stated, "@"); of == ns && len(pin) >= registry.MinPinLen && strings.HasPrefix(o.Digest, pin) {
			return stated
		}
	}
	return ns + "@" + o.Short()
}

// agreeTo is what heading's line reads with server on it, and whether it does already.
//
// A line of the plugin's for another build is refused and not added to: written beside
// it, the file would hold two answers to which servers were agreed to, and it was the
// other build they were agreed for.
func agreeTo(cfg config.Config, heading, server string) (line []string, agreed bool, verr *view.Error) {
	ns := config.PluginNamespace(heading)
	for stated := range cfg.Logins {
		if config.PluginNamespace(stated) == ns && stated != heading {
			return nil, false, view.Errorf("core.login.unapplied", "`logins.%s` is agreed for another build of %s", stated, ns).
				WithHint("`rta config repin --plugin " + ns + "` points it at the installed one, and `rta login " + ns + " --off` takes it back")
		}
	}
	line = cfg.Logins[heading]
	if slices.Contains(line, server) {
		return line, true, nil
	}
	return append(slices.Clone(line), server), false, nil
}

// loginPairs is what a yes gives: who, where, what that login may do, and to whom.
func loginPairs(ctx context.Context, ns, program, server string) []view.Pair {
	who := program + "'s login on " + server
	if name := login.Who(ctx, ns, server); name != "" {
		who = program + "'s login, " + name + " on " + server
	}
	may := program + " does not say: whatever that login may do"
	if scopes := login.May(ctx, ns, server); len(scopes) > 0 {
		may = strings.Join(scopes, ", ")
	}
	return []view.Pair{
		{Key: "act with", Value: who},
		{Key: "which may", Value: may},
		{Key: "used for", Value: "your own calls of " + ns + " to " + server + ", on the command line and in the TUI"},
		{Key: "the token", Value: "asked of " + program + " at each call, and kept nowhere"},
		{Key: "an agent", Value: "gets none of it: that takes a profile with `login:" + program + "` and a grant for it"},
	}
}

// loginOff takes the login of ns back: host's alone, or every server's when it is "".
//
// Every line that names the plugin, whichever build it is pinned to, and with neither the
// plugin nor the program asked anything: the reason to take a login back is as often that
// one of them is gone or is not what it was.
func loginOff(ns, host string, dryRun bool) (view.View, *view.Error) {
	named := func(server string) bool {
		if host == "" || server == host {
			return true
		}
		read, ok := login.Server(ns, "https://"+host)
		return ok && server == read
	}
	var gone []string
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		gone = nil
		for heading, servers := range cfg.Logins {
			if config.PluginNamespace(heading) != ns {
				continue
			}
			kept := make([]string, 0, len(servers))
			for _, server := range servers {
				if named(server) {
					gone = append(gone, server)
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
		return view.KeyValue{Pairs: []view.Pair{{Key: "unchanged", Value: "no line of logins: names " +
			textclean.Address(strings.TrimSpace(ns+" "+host)) + " — nothing written"}}}, nil
	}
	slices.Sort(gone)
	gone = slices.Compact(gone)
	for i, server := range gone {
		gone[i] = textclean.Setting(server)
	}
	key, now := "taken back", "no longer act with a login"
	if dryRun {
		key, now = "would take back", "would no longer act with a login"
	}
	servers := strings.Join(gone, ", ")
	pairs := []view.Pair{
		{Key: key, Value: servers},
		{Key: "now", Value: fmt.Sprintf("your calls of %s to %s %s", ns, servers, now)},
	}
	if program, _ := plugin.LoginProgram(ns); program != "" {
		pairs = append(pairs, view.Pair{Key: program, Value: "stays signed in"})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

func completeLoginPlugins(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for _, ns := range plugin.LoginPlugins() {
		program, _ := plugin.LoginProgram(ns)
		out = append(out, cobra.CompletionWithDesc(ns, "the login of "+program))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeLoginHosts is the servers --off can take back. Any other server is one only the
// person knows, and asking the programs which they hold is no work for a keystroke.
func completeLoginHosts(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	cfg, err := config.Load()
	if err != nil || len(args) == 0 || !mustBool(cmd, "off") {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []cobra.Completion
	for heading, servers := range cfg.Logins {
		if config.PluginNamespace(heading) != args[0] {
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
