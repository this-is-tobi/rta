package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// boundProfile is the profile resolveProfile settled on for one call: its
// name, the values it fills, and the kind of forward opened for them — the
// three plugin.Inputs fields that are the profile's, zero for none.
type boundProfile struct {
	name   string
	filled map[string]any
	tunnel plugin.Tunnel
	// coordinate is the one the forward was opened on (profile.Coordinate),
	// which only the host reads.
	coordinate string
	// conn is the connection itself: for the allowlist it states, which the run
	// resolves with as the check did (profile.Hold), and for the login it may name,
	// asked for once the address of the call is known (profile.WithLogin).
	conn config.Connection
}

// resolveProfile decides which environment this CLI invocation runs against,
// and binds this capability's share of it.
//
// Two sources, and they are deliberately not interchangeable:
//
//   - --profile names one explicitly. A profile that says nothing about this
//     plugin is an error, because somebody asked for something that cannot
//     happen.
//   - whatever `rta use` switched on applies to every plugin the profile
//     covers, and is silent about the rest. Switching on must not cost you
//     every command the environment happens not to mention.
//
// The flag wins, so a single command can reach elsewhere without disturbing the
// selection — the same relationship a shell's `cd` has with an absolute path.
//
// **Neither source can grant anything to internal/mcp.** An agent's profile
// comes from the decoded tool argument and from nowhere else, so the string a
// person consented to and the connection a call touched are the same string by
// construction. The selection reaches that side only as a refusal (see
// internal/mcp's active-profile bound), which is a direction that cannot make
// the gate and the run disagree.
//
// # The closer
//
// The second return tears down anything this opened — today, the port-forward
// a `kube:` coordinate names. It is never nil, so `defer` it on the line after
// the call and before checking the error: a failure that happens after the
// forward came up closes it here, and a connection that names no cluster
// returns a no-op.
//
// The environment is looked up in the configuration the command tree was built
// from (globalOpts.loadedConfig), not in a read of its own.
func resolveProfile(ctx context.Context, cmd *cobra.Command, c plugin.Capability,
	caller map[string]any, opts *globalOpts,
) (boundProfile, func(), *view.Error) {
	explicit := ""
	if f := cmd.Flags().Lookup("profile"); f != nil {
		explicit = strings.TrimSpace(f.Value.String())
	}
	return resolveNamed(ctx, cmd, explicit, c, caller, opts, kv.RevealAs(plugin.SurfaceCLI))
}

// resolveNamed is resolveProfile for the environment called explicit, "" for the one
// that is on, whatever the command's own flag says: a fan-out resolves several for one
// command line, at the same time, and a flag holds one. reveal reads an entry of the
// store.
func resolveNamed(ctx context.Context, cmd *cobra.Command, explicit string, c plugin.Capability,
	caller map[string]any, opts *globalOpts, reveal func(string) (string, *view.Error),
) (boundProfile, func(), *view.Error) {
	noop := func() {}
	if !plugin.Profilable(c) {
		return boundProfile{}, noop, nil
	}
	// Two answers to which environment, and no ranking a reader of the command
	// could use without looking it up: refused, as a connection typed beside
	// --profile is.
	if noProfile(cmd) && explicit != "" {
		return boundProfile{}, noop, view.Errorf("core.noprofile.both",
			"--profile and --no-profile say opposite things").
			WithHint("name the environment to run against, or leave the one that is switched on — not both")
	}
	// A connection typed on this command line (adhoc.go) is what the call
	// reaches, over whatever is switched on and instead of --profile, which it
	// cannot be combined with: two answers to where this goes, and no way to
	// rank them that a person would not have to look up.
	adHoc, stated, verr := adHocConnection(cmd, c, explicit)
	if verr != nil {
		return boundProfile{}, noop, verr
	}
	active := profile.Active()
	if explicit == "" && active == "" && !stated {
		return boundProfile{}, noop, nil
	}
	// The call leaves the environment that is on: no value of it, no credential
	// of it, and no instance of it to choose among. What it runs on is the base
	// configuration and the flags typed, as if nothing were switched on. A
	// connection typed on the line (stated, above) is already that, and says
	// where the call goes in more words, so it is the one that stands.
	if noProfile(cmd) && !stated {
		return boundProfile{}, noop, nil
	}

	var (
		name string
		conn config.Connection
	)
	switch {
	case stated:
		name, conn = profile.AdHocName, adHoc
	default:
		cfg, err := opts.loadedConfig()
		if err != nil {
			return boundProfile{}, noop, view.AsError(err, "core.profile.config")
		}
		if explicit != "" {
			name = explicit
			conn, verr = profile.Lookup(cfg, c, explicit, installed)
		} else {
			name, conn, verr = profile.Ambient(cfg, c, active, installed)
			// A call that named no environment is refused for the one that is
			// on holding several connections to this plugin, and the refusal
			// lists them. It did not ask for that environment, so the list is
			// not the only way on: the call can leave it. The same for one the
			// config does not have, which is a refusal of every call it could
			// have changed.
			if verr != nil && (verr.Code == "core.profile.instance.required" || verr.Code == "core.profile.unknown") {
				verr = withLeaveHint(cmd, verr, active)
			}
		}
		if verr != nil {
			return boundProfile{}, noop, verr
		}
	}
	if name == "" {
		return boundProfile{}, noop, nil
	}
	// Held to the connection's fence before anything is fetched or opened — a
	// credential is not read and a forward is not raised for a call that is
	// about to be refused. A person at a terminal needs no grant, but a profile
	// that says "this environment is that namespace and no other" says it to
	// whoever is typing, and the flag they typed is still a value the profile
	// has an answer to.
	if verr := profile.Fenced(name, conn, c, plugin.Inputs{
		Caller: caller, Config: PluginConfig(c), ConfigSection: PluginConfigSection(c),
	}, os.LookupEnv, plugin.SurfaceCLI); verr != nil {
		// The ways across that the refusal itself names all change the profile for
		// good — another profile, or `--only` rewritten — and the one that does
		// not, for a call that did not ask for this environment, is the one the
		// person at a terminal needs said. The same offer the instance refusal
		// makes, to the same calls and for the same reason: an environment named
		// on the line (`--profile`) was asked for, and a connection typed on it
		// is the exception already.
		if explicit == "" && !stated {
			verr = withLeaveHint(cmd, verr, active)
		}
		return boundProfile{}, noop, verr
	}
	// Fill, not Bind: this is a real run with a person waiting, so a `secrets:`
	// reference is fetched here. kv.RevealAs is injected rather than imported by
	// internal/profile, which is reached from the completion path on every
	// keystroke and has no business knowing an encrypted store exists. It is
	// told the caller is the CLI, so what it refuses with is the person's own
	// command to run and not a request to ask somebody else.
	filled, verr := profile.Fill(ctx, name, conn, c, caller, os.LookupEnv, reveal)
	if verr != nil {
		// noop, never nil: the caller defers this before checking the error,
		// so a nil here is a segfault on the *failure* path — which is the
		// path an operator with a broken credential reference reaches. It took
		// running the built binary to notice; TestResolveProfileNeverReturnsA
		// NilTeardown walks every return out of this function now.
		return boundProfile{}, noop, verr
	}
	// And the forward, if this connection names a cluster. Separate from Fill
	// because their lifetimes are: what Fill produces is true for as long as
	// the environment stands, and a forward is per call, by decision.
	// closeTunnel is never nil, so the caller defers it unconditionally.
	dialled, via, closeTunnel, verr := profile.Dial(ctx, name, conn, c, caller, plugin.SurfaceCLI)
	if verr != nil {
		return boundProfile{}, closeTunnel, verr
	}
	for input, v := range dialled {
		filled[input] = v
	}
	return boundProfile{name: name, filled: filled, tunnel: via, coordinate: profile.Coordinate(conn, via),
		conn: conn}, closeTunnel, nil
}

// installed is what this machine has registered, for profile resolution.
//
// Package state, for the reason doctor.go's pluginConfig already documents: it
// is fixed once at startup, before any command runs, and threading a registry
// through every command constructor to reach one lookup would be a wide change
// for a narrow need. A nil value resolves nothing and therefore refuses every
// external plugin's profiles — the right zero for a gate.
var installed profile.Installed

// SetInstalled records the registry profile resolution reads.
func SetInstalled(inst profile.Installed) { installed = inst }

// withTrust pairs the registry with what discovery refused to launch, so a
// profile naming a plugin that is installed-but-unapproved is told so instead
// of being told the plugin is not installed.
//
// A wrapper rather than a field on the registry: the registry's job is what
// registered, and trust is decided before registration is even attempted. The
// two facts meet here, in the one place that already holds both.
type withTrust struct{ profile.Installed }

// Plugins is the declarations of the registry it pairs, for the renamed keys a
// profile's report names (profile.Declared); embedding the interface would not
// carry the method through.
func (w withTrust) Plugins() []plugin.Plugin {
	if d, ok := w.Installed.(profile.Declared); ok {
		return d.Plugins()
	}
	return nil
}

// Untrusted reports whether this namespace names an artifact discovery found
// and did not run.
func (w withTrust) Untrusted(namespace string) bool {
	for _, u := range untrustedPluginsFound {
		if u.Name == namespace {
			return true
		}
	}
	return false
}

// MissingHint is plugindist.MissingHint over what discovery found this run.
func (w withTrust) MissingHint(namespace string) string {
	return plugindist.MissingHint(namespace, w.Plugins(), untrustedPluginsFound, failedPluginsFound)
}

// noProfile reports whether the command line leaves the environment that is
// switched on, for this call: --no-profile, which only a capability a profile
// can fill has. A command with no such flag leaves nothing.
func noProfile(cmd *cobra.Command) bool {
	f := cmd.Flags().Lookup("no-profile")
	return f != nil && f.Value.String() == "true"
}

// withLeaveHint adds to a refusal the one way across that costs the profile
// nothing: --no-profile, which runs this call on the flags typed and the base
// configuration and leaves active as it is.
//
// Only where the command has the flag — a capability no profile can fill has
// none — and only on the CLI, which is the only surface that has one: an agent
// cannot send it, and a refusal that offered it over MCP would name a way across
// that is not there. That is why this lives beside the call to resolveProfile
// and not in the words internal/profile gives every surface.
func withLeaveHint(cmd *cobra.Command, verr *view.Error, active string) *view.Error {
	if cmd.Flags().Lookup("no-profile") == nil {
		return verr
	}
	return verr.WithHint(verr.Hint + " — or --no-profile, to leave " + active + " for this call")
}

// bindProfile is resolveProfile without the fetching: what the environment
// contributes, from the config file and the process environment only.
//
// For the completion path, which runs on every keystroke and must not open an
// encrypted store, prompt, or block — the exact line internal/profile draws
// between Bind and Fill. Without it a suggestion computed the connection from
// the base configuration while the command it was completing would have run
// against the switched-on environment, so `rta pg table <tab>` on staging
// offered production's tables.
//
// Silent on every failure. A completion that refuses to answer until the
// command line is valid is a completion nobody sees.
//
// The third answer is the connection, for its fence, which completion narrows what
// it offers to: a list that named everything the connection can see would offer,
// one keystroke from accepting, what the fence will then refuse.
func bindProfile(cmd *cobra.Command, c plugin.Capability) (string, map[string]any, config.Connection) {
	if !plugin.Profilable(c) || noProfile(cmd) {
		return "", nil, config.Connection{}
	}
	explicit := ""
	if f := cmd.Flags().Lookup("profile"); f != nil {
		explicit = strings.TrimSpace(f.Value.String())
	}
	active := profile.Active()
	if explicit == "" && active == "" {
		return "", nil, config.Connection{}
	}
	cfg, err := config.Load()
	if err != nil {
		return "", nil, config.Connection{}
	}
	name := explicit
	var conn config.Connection
	var verr *view.Error
	if explicit != "" {
		conn, verr = profile.Lookup(cfg, c, explicit, installed)
	} else {
		name, conn, verr = profile.Ambient(cfg, c, active, installed)
	}
	if verr != nil || name == "" {
		return "", nil, config.Connection{}
	}
	return name, profile.Bind(name, conn, c, os.LookupEnv), conn
}

// newUseCommand implements `rta use [profile]`: the switch.
//
// It exists because the alternative is --profile on every invocation, and a
// security feature people find tedious is one they route around. Switching to
// an environment points every plugin it covers at that environment at once,
// which is the thing somebody actually does at the start of a piece of work.
//
// What it is not is a second way to authorize anything. Switching on grants
// nothing and changes no grant. On the agent side it can only *narrow*: while a
// profile is on, `rta mcp serve` refuses every other one, so switching is also
// how somebody takes an environment away from an agent without revoking
// anything.
func newUseCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use [profile]",
		Short: "Switch this machine to a configured environment",
		Long: "With a profile name, switches to it: every later command for a plugin that" +
			" profile covers runs against it, with no --profile at all.\n\n" +
			"--for gives the switch a deadline, and a profile carrying `ttl:` brings its own." +
			" When it lapses everything falls back to the base configuration on its own — a" +
			" deadline that depends on a process staying alive is not a deadline.\n\n" +
			"With no arguments, prints what is on. --off switches it back off.\n\n" +
			"Switching authorizes nothing. While a profile is on, `rta mcp serve` refuses" +
			" every profile but that one, so this is also the fastest way to take an" +
			" environment away from an agent — but it can only take away, never give.",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeProfiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			renderOpts := renderOptions(cmd, format, opts.noColor)
			v, verr := runUse(cmd, args, opts.dryRun)
			if verr != nil {
				return refuse(cmd, verr, renderOpts)
			}
			// The receipt of a switch is drawn in the colours of where it
			// switched to — or back to the operator's own when it switched
			// off — and not in those of the environment that was on a moment
			// ago, which is the one thing on the screen that would say the
			// switch had not happened.
			if !opts.dryRun {
				if cfg, err := config.Load(); err == nil {
					ApplyTheme(cfg, profile.Active())
				}
			}
			return cli.Render(cmd.OutOrStdout(), v, renderOpts)
		},
	}
	cmd.Flags().Bool("off", false, "switch off, back to the base configuration")
	cmd.Flags().String("for", "", "switch off again after this long, in days too: 8h, 1d (overrides the profile's ttl)")
	completeFlag(cmd, "for", completeWindow)
	return cmd
}

// completeWindow offers durations for `rta use --for`, the profile's own ttl
// first when the name is already on the line.
//
// A duration is free text and stays free text — this is a list to pick from,
// not a set to be held to. But the value somebody most often wants is the one
// the profile already declares, and asking them to go and read it is how a
// deadline ends up being typed wrong or left off.
//
// Every entry must parse as a Go duration, because the flag is a Duration and
// a suggestion the flag then rejects is worse than none.
func completeWindow(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	out := make([]cobra.Completion, 0, 5)
	seen := map[string]bool{}
	add := func(value, desc string) {
		d, err := format.ParseDuration(value)
		if err != nil || seen[format.Duration(d)] {
			return
		}
		seen[format.Duration(d)] = true
		out = append(out, cobra.CompletionWithDesc(format.Duration(d), desc))
	}
	if len(args) == 1 {
		if cfg, err := config.Load(); err == nil {
			if p, known := cfg.Profiles[args[0]]; known && p.TTL != "" {
				add(p.TTL, "what "+args[0]+" declares")
			}
		}
	}
	add("15m", "a quick look")
	add("1h", "a task")
	add("8h", "a working day")
	return out, cobra.ShellCompDirectiveNoFileComp
}

func completeProfiles(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return profileCompletions(false), cobra.ShellCompDirectiveNoFileComp
}

// completeProfileRefs is completeProfiles with each labeled instance beside
// its environment, staging/analytics after staging, for `rta profile show`,
// which takes either. Not for `rta use`, which refuses an instance: offered
// there, the completion would be a refusal one keystroke away.
func completeProfileRefs(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return profileCompletions(true), cobra.ShellCompDirectiveNoFileComp
}

// profileCompletions lists every configured profile, described by its note
// or the plugins it names, and with instances each labeled instance in it,
// described by where it points — the one line that tells two apart, where
// the note is the environment's and the same for all of them.
func profileCompletions(instances bool) []cobra.Completion {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	var caps []plugin.Capability
	if installed != nil {
		caps = installed.Capabilities()
	}
	var out []cobra.Completion
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		desc := p.Note
		if desc == "" {
			desc = strings.Join(p.Namespaces(), ", ")
		}
		out = append(out, cobra.CompletionWithDesc(name, desc))
		if !instances {
			continue
		}
		var seen []string
		for _, key := range p.PluginKeys() {
			if ns, label, _ := config.SplitKey(key); label != "" && !slices.Contains(seen, label) {
				seen = append(seen, label)
				out = append(out, cobra.CompletionWithDesc(name+"/"+label, connAddress(ns, caps, p.Plugins[key], p.Note)))
			}
		}
	}
	return out
}

// useWindow reads --for the way a lock's window and an audit window are read, so
// 1d is a day here too; a Duration flag stopped at the unit a person who wants
// the switch to last through tomorrow reaches for.
func useWindow(cmd *cobra.Command) (time.Duration, *view.Error) {
	raw, _ := cmd.Flags().GetString("for")
	if !cmd.Flags().Changed("for") {
		return 0, nil
	}
	window, err := format.ParseWindow(raw)
	if err != nil {
		wrong := "is not a length of time"
		if errors.Is(err, format.ErrNoUnit) {
			wrong = "has no unit"
		}
		return 0, &view.Error{Code: CodeUsage, Message: fmt.Sprintf("--for %q %s", raw, wrong),
			Hint: "give a length of time — `30m`, `2h`, `1d`"}
	}
	return window, nil
}

// checkUseWindow refuses a --for that would be dropped. The flag was read only
// in the branch that switches a profile on, and as "unset" whenever it was not
// positive, so `rta use --for 2h` printed what was on and said nothing of the
// two hours, and `rta use staging --for -5m` — or `--for 0` — switched staging
// on with no deadline at all, the one answer a person typing a deadline did not
// ask for. A deadline that is not applied is worse than one that is refused.
func checkUseWindow(cmd *cobra.Command, args []string, off bool, window time.Duration) *view.Error {
	if !cmd.Flags().Changed("for") {
		return nil
	}
	switch {
	case off:
		return &view.Error{Code: CodeUsage, Message: "--off and --for say two different things",
			Hint: "--off ends a switch and --for sets the end of one; drop either"}
	case len(args) == 0:
		return &view.Error{Code: CodeUsage,
			Message: "--for gives a switch its deadline, and no profile was named to switch to",
			Hint:    "`rta use <profile> --for 2h` switches it on until then"}
	case window <= 0:
		return &view.Error{Code: CodeUsage,
			Message: "--for " + window.String() + " would end the switch before it began",
			Hint: "give a length of time — `30m`, `2h` — or leave --for off for the profile's own " +
				"ttl, or none"}
	}
	return nil
}

func runUse(cmd *cobra.Command, args []string, dryRun bool) (view.View, *view.Error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, view.AsError(err, "core.profile.config")
	}
	off, _ := cmd.Flags().GetBool("off")
	window, verr := useWindow(cmd)
	if verr != nil {
		return nil, verr
	}
	if verr := checkUseWindow(cmd, args, off, window); verr != nil {
		return nil, verr
	}
	now := time.Now()

	switch {
	case off:
		// Said as what happened, not as the state it left: the state after
		// switching off is "nothing switched on" whether staging was on a
		// moment ago or nothing ever was, and printing that alone read, right
		// after `rta use --off`, as "there was nothing to switch off".
		//
		// A switch that lapsed is kept apart from one never made, for the
		// reason currentView keeps them apart: `rta use` has just answered
		// "staging lapsed", and --off calling the same record "nothing was
		// switched on" contradicts it while clearing it.
		//
		// A file that does not verify is a third case, and the one this
		// command exists for: it holds every profile shut to agents, doctor
		// names --off as the way out, and read the lenient way it answered
		// "nothing to switch off" to the person about to open the fence.
		// Why it was not believed is said back to the operator, and is not a
		// failure of this command, which is the remedy for it.
		s, readErr := profile.ReadSelection()
		unbelieved := ""
		if readErr != nil {
			unbelieved = readErr.Error()
		}
		was := s.Name(now)
		lapsed := was == "" && s.Active != ""
		if dryRun {
			switch {
			case unbelieved != "":
				return view.Text{Body: "Would write the selection file again with nothing switched on — it does not " +
					"verify now (" + unbelieved + "), so every profile is refused to agents."}, nil
			case lapsed:
				return view.Text{Body: s.Active + " has already lapsed, so there is nothing to switch off."}, nil
			case was == "":
				return view.Text{Body: "Nothing is switched on, so there is nothing to switch off."}, nil
			}
			return view.Text{Body: "Would switch off " + was + " — commands would run against the base configuration."}, nil
		}
		if verr := profile.SaveSelection(profile.Selection{}); verr != nil {
			return nil, verr
		}
		switch {
		case unbelieved != "":
			return view.Text{Body: "Wrote the selection file again with nothing switched on — it did not verify (" +
				unbelieved + "); agents can name profiles again, and commands run against the base configuration."}, nil
		case lapsed:
			return view.Text{Body: s.Active + " had already lapsed — commands already run against the base configuration."}, nil
		case was == "":
			return view.Text{Body: "Nothing was switched on — commands already run against the base configuration."}, nil
		}
		return view.Text{Body: "Switched off " + was + " — commands run against the base configuration."}, nil
	case len(args) == 0:
		// Read strictly for the same reason --off is: the refusal an agent
		// meets while the file does not verify sends the operator here, and
		// "Nothing switched on" is what the lenient read makes of it.
		s, err := profile.ReadSelection()
		if err != nil {
			return view.Text{Body: "Cannot tell what is switched on: " + unverifiedSelection(err) + "."}, nil
		}
		return currentView(cfg, s, now), nil
	default:
		name := strings.TrimSpace(args[0])
		// A switch is the whole environment; an instance is one connection
		// inside it. `rta use staging/analytics` is refused rather than
		// silently narrowed to `staging`, because the two would then be one
		// keystroke apart and mean the same thing — and the operator who
		// typed the instance believes something narrower happened.
		if instance := config.RefInstance(name); instance != "" {
			return nil, view.Errorf("core.profile.instance.unusable",
				"%q names one connection; a switch is the whole environment", name).
				WithHint("`rta use " + config.RefName(name) + "` switches it on — the instance is " +
					"picked per call, with `--profile " + name + "`, and per grant")
		}
		p, ok := cfg.Profiles[name]
		if !ok {
			return nil, unknownProfile(cfg, name)
		}
		if !p.Trusted() {
			return nil, view.Errorf("core.profile.untrusted",
				"profile %q comes from a working-directory config file, so nothing honours it", name).
				WithHint("set $RTA_CONFIG to name that file deliberately")
		}
		// An unreadable ttl is refused here too, not only by Lookup. Otherwise
		// `rta use prod` on a profile carrying `ttl: 1hour` reports success and
		// stores a switch with no deadline at all — the operator wrote the line
		// precisely so that production activations expire, and the failure is
		// silent in the direction that keeps them there.
		if p.BadTTL() {
			return nil, view.Errorf("core.profile.ttl",
				"profile %q has ttl %q, which is not a duration", name, p.TTL).
				WithHint("write it as `30m`, `2h`, `12h` — or remove it for no deadline")
		}
		// An environment that cannot resolve cannot be switched to. Allowing it
		// would leave every later command for every plugin it covers failing
		// with a message about a connection the operator believes they chose
		// deliberately — and `rta use` would have said nothing at the one moment
		// they were looking. The TUI already refuses; this is the same rule on
		// the surface where somebody is more likely to be scripting it.
		for _, problem := range profile.Check(cfg, installed) {
			if problem.Name == name {
				return nil, view.Errorf("core.profile.unusable",
					"%s cannot be used: %s", name, problem.Reason).
					WithHint(problem.Hint)
			}
		}
		s := profile.Selection{Active: name}
		// The flag beats the profile's own ttl, and the profile's ttl beats
		// nothing at all. A production environment declaring `ttl: 1h` is
		// temporary even when somebody switches to it in a hurry, which is the
		// only time it matters.
		if window <= 0 {
			if d, has := p.Window(); has {
				window = d
			}
		}
		if window > 0 {
			until := now.Add(window)
			s.Until = &until
		}
		if dryRun {
			return currentView(cfg, s, now), nil
		}
		if verr := profile.SaveSelection(s); verr != nil {
			return nil, verr
		}
	}
	return currentView(cfg, profile.LoadSelection(), now), nil
}

// newProfileCommand implements `rta profile list|show`.
//
// Read-only and human-only. It is the answer to "what environments do I have,
// and which one is a grant about" — a question the operator has to be able to
// ask before issuing consent, and which `rta grant list` can only half answer
// because it knows the names and not what they point at.
//
// Not a plugin, deliberately: a Read capability is exposed over MCP by
// default, and the operator's whole connection inventory is exactly what an
// ungranted agent must not be handed. Living here keeps it off that surface by
// construction rather than by a flag somebody has to remember.
func newProfileCommand(reg *registry.Registry, opts *globalOpts) *cobra.Command {
	render := viewRender(opts, false)
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "The environments you have configured",
		Long: "A profile is a named environment across every plugin that has something in it:" +
			" `rta use proj1-staging` points pg, s3 and vault at staging at once, and" +
			" `rta grant allow pg.query --profile proj1-staging --ttl 1h` lets an agent reach" +
			" that one for an hour. Both halves name the same thing on purpose.",
		RunE: groupRunE,
	}
	list := &cobra.Command{
		Use:               "list",
		Annotations:       readOnly(),
		Short:             "List configured environments and whether each one is usable",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load()
			if err != nil {
				return render(cmd, nil, view.AsError(err, "core.profile.config"))
			}
			t := profileTable(cfg, reg)
			// The table even when nothing is configured, and the sentence
			// beside it for a person: see view.Table.Empty. This swapped in
			// a text view for pretty output, the one place it could see the
			// format, which put the sentence into a pipe too and left -o md
			// a heading row over nothing.
			if len(t.Rows) == 0 {
				t.Empty = "No profile is configured yet — `rta profile set <name> --plugin <plugin> " +
					"--set key=value` writes one, and `rta use <name>` switches it on."
			}
			return render(cmd, t, nil)
		},
	}
	show := &cobra.Command{
		Use:               "show <profile>",
		Annotations:       readOnly(),
		Short:             "What one environment sets, and where each value comes from",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeProfileRefs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return render(cmd, nil, view.AsError(err, "core.profile.config"))
			}
			card, verr := showProfile(cfg, args[0], reg)
			return render(cmd, card, verr)
		},
	}
	cmd.AddCommand(list, show, profileSetCommand(reg, render, opts), profileRemoveCommand(reg, render, opts),
		profileRepinCommand(reg, render, opts))
	return cmd
}

// storeClosedSentence says that credentials come from a store that exists and
// that a server started from this shell could not open, and what lets one.
//
// Said by doctor alone: a listing has no business opening a store to find out,
// and whether this environment can is the one thing knowable without. It is
// judged from the shell doctor runs in because that is all doctor can see — the
// same proxy `profile` rows use for an unexported RTA_PROFILE_* variable — so
// it says "from this shell", and an operator who gives the server its
// passphrase in its own environment reads it as the reminder it is. Over MCP a
// refused credential is never read to the agent, so this is the row the
// operator finds, and the ways out are named in it: the passphrase for a server
// to open this store, a key it opens without one, or these entries exposed.
func storeClosedSentence(subject string, entries []string) string {
	return fmt.Sprintf("%s from the store (%s), which a server started from this shell could not open: "+
		"a call an agent makes through such a profile is refused unless the server's own environment sets "+
		"RTA_KV_PASSPHRASE, the store has a key it opens unattended (`rta kv rekey --generate`), or `%s` lets "+
		"programs read %s alone",
		subject, strings.Join(entries, ", "), plugin.SurfaceCLI.Call("kv.expose",
			plugin.Arg{Name: "key", Value: entries, Positional: true}), format.Plural(len(entries), "it", "them"))
}

// storeLacksSentence says that credentials come from entries a store that opens
// from this environment does not hold, and what makes the first. The store is
// there and so is the profile: what a call fails on is an entry nobody made.
func storeLacksSentence(entries []string) string {
	return fmt.Sprintf("%s from the store (%s), and the store holds no %s — `rta kv set %s` makes %s",
		format.Count(len(entries), "profile credential comes", "profile credentials come"),
		strings.Join(entries, ", "), format.Plural(len(entries), "such entry", "such entries"),
		entries[0], format.Plural(len(entries), "it", "the first"))
}

func profileTable(cfg config.Config, reg *registry.Registry) view.Table {
	problems := map[string]string{}
	for _, p := range profile.Check(cfg, withTrust{reg}) {
		if _, already := problems[p.Name]; !already {
			problems[p.Name] = p.Reason
		}
	}
	notes := map[string]string{}
	for _, p := range profile.Notes(cfg, withTrust{reg}) {
		if _, already := notes[p.Name]; !already {
			notes[p.Name] = p.Reason
		}
	}
	// A profile that resolves and cannot be used: listed ok, it was the page that
	// contradicted `rta doctor` about the same profile in the same second, and the
	// first thing a person who copied the docs' example read before a first call
	// failed on a credential. Said beside whatever else is noted, since both are
	// true of it.
	for _, name := range cfg.ProfileNames() {
		if _, invalid := problems[name]; invalid {
			continue
		}
		if entries := kv.UnreadableEntries(name, cfg.Profiles[name]); len(entries) > 0 {
			reason := kv.NoStoreReason(plugin.SurfaceCLI, entries)
			if already, noted := notes[name]; noted {
				reason = already + "; " + reason
			}
			notes[name] = reason
		}
	}
	active := profile.Active()
	t := view.Table{Columns: []view.Column{
		{Name: "Profile", Kind: view.KindName},
		{Name: "Plugins"},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Screen"},
		// Whether the profile has colours of its own, and how many: the one place
		// the list says that switching to it changes what the screen looks like.
		{Name: "Theme"},
		{Name: "Note"},
	}}
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		status, grade := "ok", view.GradeOK
		note := p.Note
		if reason, bad := problems[name]; bad {
			// An invalid profile is unnameable everywhere else, so this is the
			// one screen that has to say why rather than pretend it is absent.
			status, grade, note = "invalid", view.GradeFail, reason
		} else if reason, noted := notes[name]; noted {
			// Usable, and not as written: `profile set` refuses to write
			// what this says, so listing the hand-written line as ok was
			// the page and the command disagreeing about one value. The
			// one switched on keeps saying so, in the colour of the
			// warning: it is the one every command is running through.
			status, grade, note = "warn", view.GradeWarn, reason
			if name == active {
				status = "on"
			}
		} else if name == active {
			status = "on"
		}
		// Counted as applied: an entry the palette leaves out paints nothing, and
		// a count that includes it says the opposite of the warning in Note.
		colours := ""
		if n := len(profile.ThemeStanding(cfg, name)); n > 0 {
			colours = format.CountOf(n, "colour")
		}
		t.Add(view.Name(name), view.Plain(strings.Join(p.Namespaces(), " ")), view.Status(status, grade),
			view.Plain(p.Dashboard.Describe()), view.Plain(colours), view.Plain(note))
	}
	t.Total = len(t.Rows)
	if _, known := cfg.Profiles[active]; active != "" && !known {
		gone := profile.Gone(cfg, active)
		t.Warnings = append(t.Warnings, view.Error{Code: gone.Code, Advisory: true,
			Message: gone.Message + " — `rta use --off` switches it off"})
	}
	return t
}

// showProfile is the page `rta profile show ref` prints: the environment a
// profile's name names, and for an instance reference, staging/analytics,
// the one connection in it that --profile staging/analytics reaches.
//
// A reference and not only a name, because the rest of rta hands one out: a
// value refused where an instance set it names `rta profile show
// staging/analytics` as the page that shows its block, and the page refused
// the reference as a profile nobody configured. Shown inside its environment
// — the note, the colour and the ttl are the profile's, and bind a call
// through the instance as much as one through the name — with every other
// connection left out, since the question was about one of them, and with
// the problems and warnings of the connection it shows alone.
//
// A name the config holds as it is written is shown as it is, whatever it
// holds, as it always was: an invalid name is still one somebody wrote, and
// this is where they read what it says.
func showProfile(cfg config.Config, ref string, reg *registry.Registry) (view.View, *view.Error) {
	if p, ok := cfg.Profiles[ref]; ok {
		return profileCard(cfg, ref, p, reg), nil
	}
	name, instance := config.RefName(ref), config.RefInstance(ref)
	if instance == "" {
		return nil, unknownProfile(cfg, ref)
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return nil, unknownProfile(cfg, name)
	}
	only := p
	only.Plugins = map[string]config.Connection{}
	var held []string
	for _, key := range p.PluginKeys() {
		_, label, _ := config.SplitKey(key)
		if label == instance {
			only.Plugins[key] = p.Plugins[key]
		}
		if label != "" && !slices.Contains(held, name+"/"+label) {
			held = append(held, name+"/"+label)
		}
	}
	if len(only.Plugins) == 0 {
		hint := "it holds no labeled instance — `rta profile show " + name + "` shows the whole of it"
		if len(held) > 0 {
			hint = "it has: " + strings.Join(held, ", ")
		}
		return nil, view.Errorf("core.profile.instance", "profile %q has no instance called %q", name, instance).
			WithHint(hint)
	}
	card := profileCard(cfg, name, only, reg)
	card.Pairs = slices.Insert(card.Pairs, 1, view.Pair{Key: "instance",
		Value: instance + " — `rta profile show " + name + "` shows every connection in " + name})
	return card, nil
}

// alongside is scope with the one profile p under name and no other: the
// configuration an environment is judged in on its own page, which is the
// operator's own palette and views and not the other profiles.
func alongside(scope config.Config, name string, p config.Profile) config.Config {
	scope.Profiles = map[string]config.Profile{name: p}
	return scope
}

// profileCard is the page for one environment, read in the configuration
// around it: what it lies over is part of what it says, since a colour that
// would make a status read as another is judged against the operator's own
// block, and whether a profile's own screen has a name that is taken is in the
// views that configuration states under `dashboard: views:`, not in the profile.
func profileCard(scope config.Config, name string, p config.Profile, reg *registry.Registry) view.KeyValue {
	pairs := []view.Pair{{Key: "profile", Value: name, Status: view.GradePlain}}
	if p.Note != "" {
		pairs = append(pairs, view.Pair{Key: "note", Value: p.Note, Status: view.GradePlain})
	}
	if p.Color != "" {
		what := p.Color + " — the badge every command prints while this is switched on, and the screen's primary colour"
		if p.BadColor() {
			// Shown rather than hidden. An operator who wrote a colour and
			// sees no badge is owed the reason here, where they are looking at
			// the profile, and not only from `rta doctor`.
			what = p.Color + " — not a colour, so nothing is painted; the form is #rrggbb"
		}
		pairs = append(pairs, view.Pair{Key: "color", Value: what})
	}
	alone := alongside(scope, name, p)
	if standing := profile.ThemeStanding(alone, name); len(standing) > 0 {
		// What stands, and not what was written: a line the palette leaves out
		// paints nothing, and this row says what the palette is while the profile is
		// on. The warning rows below say which entries were left out and why, so
		// nothing a person wrote is missing from the page.
		slots := make([]string, 0, len(standing))
		for slot := range standing {
			slots = append(slots, slot)
		}
		sort.Strings(slots)
		for i, slot := range slots {
			slots[i] = slot + "=" + standing[slot]
		}
		pairs = append(pairs, view.Pair{Key: "theme", Value: strings.Join(slots, " ") +
			" — the palette while this is switched on, over yours"})
	}
	if p.TTL != "" {
		pairs = append(pairs, view.Pair{Key: "ttl", Value: p.TTL + " per switch"})
	}
	switch {
	case p.Dashboard.Inline != nil:
		pairs = append(pairs, view.Pair{Key: "dashboard", Value: p.Dashboard.Describe() +
			" — its own screen, drawn while this is switched on; `rta dashboard list --view " + name + "` lists it"})
	case len(p.Dashboard.Names) > 0:
		pairs = append(pairs, view.Pair{Key: "dashboard", Value: p.Dashboard.Describe() +
			" — the screens linked to this environment: the first is drawn while it is switched on, V walks the others and v walks them back; `rta dashboard views` lists them"})
	}
	for _, key := range p.PluginKeys() {
		conn := p.Plugins[key]
		pairs = append(pairs, view.Pair{Key: "plugin", Value: key})
		// The coordinate first, because it is the one line that answers
		// "where does this actually go?" — and because it changes what every
		// line under it means: a `set:` host beside a `kube:` coordinate is
		// two statements about the destination, and the forward is the one
		// that wins. A page describing a connection that did not mention the
		// tunnel would be describing somewhere else.
		if conn.Kube != "" {
			pairs = append(pairs, view.Pair{Key: "  kube", Value: textclean.Setting(conn.Kube) + " (port-forward, per call)"})
			pairs = append(pairs, tunnelledPairs(config.PluginNamespace(key), reg)...)
		}
		if conn.SSH != "" {
			pairs = append(pairs, view.Pair{Key: "  ssh", Value: textclean.Setting(conn.SSH) + " (ssh tunnel, per call)"})
			pairs = append(pairs, tunnelledPairs(config.PluginNamespace(key), reg)...)
		}
		set := make([]string, 0, len(conn.Set))
		for k := range conn.Set {
			set = append(set, k)
		}
		sort.Strings(set)
		// A `set:` key naming a declared secret is redacted, and the reason is
		// that this is a mistake somebody makes rather than a thing they do.
		//
		// `secrets:` holds a reference and `set:` holds a value, so a password
		// typed into `set:` is inert — nothing reads it, and Check says so
		// below. What it is not is harmless: the config file is written 0644
		// because it is documented to hold no secrets, and this command exists
		// to be read and pasted. Printing the literal back, in the pretty view
		// and in --output json, turns one wrong line in a file into a
		// credential on a screen and in a ticket.
		//
		// Redacted by the plugin's own declaration rather than by guessing at
		// names like "password": what counts as a secret is something the
		// capability already states, and a name it does not state is where a
		// mistyped one is.
		ns := config.PluginNamespace(key)
		declared := reg.DeclaredBy(ns)
		for _, k := range set {
			shown, why := profile.Shown(declared, k, conn.Set[k])
			value := fmt.Sprint(shown)
			switch why {
			case profile.WithheldCredential:
				value = "(redacted — a secret under `set:` is inert; map it with `secrets:` instead)"
			case profile.WithheldUnknown:
				value = unknownKeyShown(ns, declared, k)
			}
			pairs = append(pairs, view.Pair{Key: "  set:" + k, Value: value, Status: view.GradePlain})
		}
		pairs = append(pairs, fencePairs(ns, declared, conn)...)
		pairs = append(pairs, credentialPairs(name, key, conn, reg)...)
	}
	// withTrust rather than the bare registry, so this page distinguishes
	// "not installed" from "installed and not approved" exactly as `rta use`
	// does. The two are one command apart and the second is what a rebuild
	// produces every time; `rta use` was taught the difference and the page
	// beside it was not, which is this file's recorded failure mode.
	problems := profile.Check(alone, withTrust{reg})
	pairs = append(pairs, saidOnce("problem", problems)...)
	pairs = append(pairs, saidOnce("warning", profile.Notes(alone, withTrust{reg}))...)
	// After the rows above, so it is the last thing `rta profile set` prints about
	// what it just wrote — this page is that command's receipt — and the one line
	// that says what to run next. An invalid profile is not told: its problem
	// rows are the thing to fix first, and doctor skips it the same way.
	if entries := kv.UnreadableEntries(name, p); len(problems) == 0 && len(entries) > 0 {
		pairs = append(pairs, view.Pair{Key: "warning", Value: kv.NoStoreReason(plugin.SurfaceCLI, entries)})
	}
	return view.KeyValue{Pairs: pairs}
}

// fencePairs is a connection's `only:` block as the page prints it: one row per
// fenced key, with what the connection reaches through it.
//
// Said as a different kind of row from `set:`'s, because it is a different kind
// of statement: a `set:` row is where the call goes unless somebody says
// otherwise, and an `only:` row is the list nobody can go outside. A list that
// is not a list is printed as what it is, beside the problem row that refuses
// it, so the page does not hide the line the problem is about.
func fencePairs(ns string, declared []plugin.Capability, conn config.Connection) []view.Pair {
	keys := make([]string, 0, len(conn.Only))
	for k := range conn.Only {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]view.Pair, 0, len(keys))
	for _, k := range keys {
		shown, why := profile.Shown(declared, k, conn.Only[k])
		value := fmt.Sprint(shown) + " (written as something other than a list)"
		list, isList := plugin.FenceList(shown)
		switch {
		case why == profile.WithheldCredential:
			value = "(redacted — a credential is mapped with `secrets:`, and no list of them belongs in a file)"
		case why == profile.WithheldUnknown:
			value = unknownKeyShown(ns, declared, k)
		case isList:
			entries := make([]string, len(list))
			for i, e := range list {
				entries[i] = fmt.Sprint(e)
			}
			value = strings.Join(entries, ", ") + " (and nothing else)"
		}
		pairs = append(pairs, view.Pair{Key: "  only:" + k, Value: value, Status: view.GradePlain})
	}
	return pairs
}

// unknownKeyShown stands for the value of a key that nothing ns declares goes by. Its
// name is on the row and what is wrong with it is on a row of its own, so all that is
// left to say is why the value is not there.
//
// A plugin that is not registered declares nothing, which is not a plugin that says no.
func unknownKeyShown(ns string, declared []plugin.Capability, key string) string {
	if len(declared) == 0 {
		return fmt.Sprintf(redactedOpen+"%s is not registered, so nothing says it is not a credential)", ns)
	}
	return fmt.Sprintf(redactedOpen+"nothing in %s is called %q, so nothing says it is not a credential)", ns, key)
}

// saidOnce is the problem rows of a profile's page, or its warning rows,
// each keyed key: each said once, naming the entries it is about, and what
// to do about it.
//
// Check reports a problem per entry, in words that name the plugin and not
// the entry, since `rta use` refuses with the first of them alone. Printed a
// row each, an unregistered plugin under two instance labels was two
// identical rows, "profile names "ghost", which is not a registered plugin",
// and neither said which of the entries the page lists above it was meant.
// Rows in the same words are one row, under every entry they are about, in
// the order the page lists them. A warning (profile.Notes) is worded the
// same way and said the same way.
func saidOnce(key string, problems []profile.Problem) []view.Pair {
	groups := byWords(problems)
	pairs := make([]view.Pair, 0, len(groups))
	for _, g := range groups {
		value := g.reason
		if entries := g.entries(); len(entries) > 0 {
			value = "under " + strings.Join(entries, ", ") + ": " + value
		}
		if g.hint != "" {
			value += " — " + g.hint
		}
		pairs = append(pairs, view.Pair{Key: key, Value: value})
	}
	return pairs
}

// sameWords is the problems said in the same words, a reason and its hint,
// and the profiles and entries they are about, each once, in the order they
// were found.
type sameWords struct {
	reason, hint string
	// profiles are the profiles named, and within[p] p's entries named;
	// whole a profile named by a problem about it rather than one entry.
	profiles []string
	within   map[string][]string
	whole    map[string]bool
}

// byWords gathers problems into the sameWords each is one of, in the order
// the first of each was found: the one grouping of a profile's page
// (saidOnce) and doctor's rows (groupedProblems), which grouped by the same
// words with a grouper each, one naming the entries and the other counting
// them.
func byWords(problems []profile.Problem) []*sameWords {
	var groups []*sameWords
	seen := map[[2]string]*sameWords{}
	for _, p := range problems {
		words := [2]string{p.Reason, p.Hint}
		g, ok := seen[words]
		if !ok {
			g = &sameWords{reason: p.Reason, hint: p.Hint, within: map[string][]string{}, whole: map[string]bool{}}
			seen[words] = g
			groups = append(groups, g)
		}
		if !slices.Contains(g.profiles, p.Name) {
			g.profiles = append(g.profiles, p.Name)
		}
		switch {
		case p.Plugin == "":
			g.whole[p.Name] = true
		case !slices.Contains(g.within[p.Name], p.Plugin):
			g.within[p.Name] = append(g.within[p.Name], p.Plugin)
		}
	}
	return groups
}

// words is the reason and its hint in one sentence, as profile.Problem says them.
func (g *sameWords) words() string {
	if g.hint == "" {
		return g.reason
	}
	return g.reason + " (" + g.hint + ")"
}

// places names every profile and entry g is about, after how many they are.
func (g *sameWords) places() string {
	// A profile refused whole is named alone, and an entry after its
	// profile's name: a group never mixes the two, since the reason a
	// whole profile is refused is never a reason one entry is.
	named := make([]string, len(g.profiles))
	entries := 0
	for i, name := range g.profiles {
		named[i] = name
		if within := g.within[name]; len(within) > 0 {
			named[i] += ": " + strings.Join(within, ", ")
			entries += len(within)
		}
	}
	where, sep := format.CountOf(len(g.profiles), "profile"), ", "
	if entries > 0 {
		// A semicolon between profiles, since a comma already parts the
		// entries within one.
		where, sep = format.CountOf(entries, "entry")+" in "+where, "; "
	}
	return where + " (" + strings.Join(named, sep) + ")"
}

// onePlace is the one problem g is, when it is about one profile, or one
// entry of one, however many times it was found there.
func (g *sameWords) onePlace() (profile.Problem, bool) {
	if len(g.profiles) != 1 {
		return profile.Problem{}, false
	}
	name := g.profiles[0]
	one := profile.Problem{Name: name, Reason: g.reason, Hint: g.hint}
	switch within := g.within[name]; {
	case len(within) == 0:
		return one, true
	case len(within) == 1 && !g.whole[name]:
		one.Plugin = within[0]
		return one, true
	}
	return profile.Problem{}, false
}

// entries is every entry g names, across its profiles, each once.
func (g *sameWords) entries() []string {
	var out []string
	for _, name := range g.profiles {
		for _, e := range g.within[name] {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	return out
}

// credentialPairs lists every credential this plugin can take and where this
// profile gets it — in the precedence order it is actually resolved in, because
// "which of these two wins" is the question somebody has when both are present.
//
// The credential half is the half people get wrong. A profile can never carry a
// secret in the file (Config is refused on a Secret), so the only ways one
// reaches a connection are the variable and the `secrets:` reference, and naming
// them here is the difference between a working environment and a connection
// that fails authentication for no visible reason.
func credentialPairs(name, key string, conn config.Connection, reg *registry.Registry) []view.Pair {
	refs := map[string]config.SecretRef{}
	for _, r := range conn.SecretRefs() {
		refs[r.Input] = r
	}
	var pairs []view.Pair
	seen := map[string]bool{}
	// A labeled instance has no environment channel — see profile.Bind: a
	// variable for `staging/analytics` would be forgeable by naming a profile
	// carefully, so none is read. This page used to name the default
	// instance's variable for it anyway, and report that variable as filling
	// it when it was exported: an export meant for the main database shown as
	// the analytics one's credential, by the page that exists to say which.
	_, instance, _ := config.SplitKey(key)
	for _, f := range profileSecrets(config.PluginNamespace(key), reg) {
		seen[f] = true
		ref, referenced := refs[f]
		if instance != "" {
			value := "not mapped — a labeled instance takes its credentials from `secrets:` only"
			if referenced {
				value = profile.ShownRef(ref)
			}
			pairs = append(pairs, view.Pair{Key: "  credential:" + f, Value: value})
			continue
		}
		env := plugin.ProfileEnvVar(name, f)
		_, exported := os.LookupEnv(env)

		var value string
		switch {
		case exported && referenced:
			value = "$" + env + " (set — wins over " + profile.ShownRef(ref) + ")"
		case exported:
			value = "$" + env + " (set)"
		case referenced:
			value = profile.ShownRef(ref)
		default:
			value = "$" + env + " (not set) — or map one with `secrets:`"
		}
		pairs = append(pairs, view.Pair{Key: "  credential:" + f, Value: value})
	}
	// A reference onto an input no capability here declares would never take
	// effect, and Fill refuses it at run time. Saying so on the page that
	// describes the profile is where somebody can act on it.
	//
	// **Asked the way Fill asks it, which is not the way the rows above are
	// chosen.** Those list the namespace's *Secret* inputs, because a page
	// about credentials should offer the credentials. What a `secrets:` block
	// may target is wider: Fill gates on ProfileFillable, so any input an
	// operator could have configured can be filled from a store entry or a
	// cluster Secret — mapping `user` onto a Secret's `username` key is an
	// ordinary thing to want and it works. Reusing the narrower list here
	// called that a problem while the call it described ran perfectly well,
	// which is the report-versus-reality drift this repo has recorded three
	// times. The rule that decides is the one on the path that uses the value.
	fillable := profileFillableInputs(config.PluginNamespace(key), reg)
	known := registeredNamespace(config.PluginNamespace(key), reg)
	for _, r := range conn.SecretRefs() {
		switch {
		case seen[r.Input]:
			// Already printed as a credential row above.
		case fillable[r.Input]:
			// Filled, and not a credential — so it is not in the rows above
			// and would otherwise be invisible. It still decides what the
			// connection is, which is exactly what this page is for.
			pairs = append(pairs, view.Pair{
				Key: "  " + r.Input, Value: profile.ShownRef(r) + " (from the connection)"})
		case !known:
			// Same guard as the coordinate row above: with nothing registered
			// under this namespace there is no declaration to hold the
			// mapping against, and the pin row already says why.
			pairs = append(pairs, view.Pair{
				Key: "  " + r.Input, Value: profile.ShownRef(r)})
		default:
			pairs = append(pairs, view.Pair{
				Key:   "  problem",
				Value: "secrets." + r.Input + " names an input " + config.PluginNamespace(key) + " does not offer",
			})
		}
	}
	return pairs
}

// profileFillableInputs is the set a `secrets:` reference may target: every
// input of this namespace that plugin.ProfileFillable admits.
//
// The same question internal/profile.Fill asks, asked here so a report and a
// run cannot disagree about whether a mapping takes effect.
func profileFillableInputs(ns string, reg *registry.Registry) map[string]bool {
	out := map[string]bool{}
	for _, c := range reg.DeclaredBy(ns) {
		for _, f := range c.Inputs {
			if plugin.ProfileFillable(c, f) {
				out[f.Name] = true
			}
		}
	}
	return out
}

// profileSecrets lists the Secret inputs a namespace declares that a profile is
// allowed to fill, sorted and deduplicated across its capabilities.
func profileSecrets(ns string, reg *registry.Registry) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range reg.Capabilities() {
		if plugin.Namespace(c.ID) != ns {
			continue
		}
		for _, f := range c.Inputs {
			if !f.Type.Sensitive() || !plugin.ProfileFillable(c, f) || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// plaintextCredentials is the names under a profile's `set:` whose value is a
// credential: the ones profileSecrets lists, and those of the capabilities this rta
// refuses to run. The second are kept off the screen and out of the file like the
// first, and listed nowhere, since their names were held to no rule.
func plaintextCredentials(ns string, reg *registry.Registry) map[string]bool {
	out := map[string]bool{}
	for _, name := range profileSecrets(ns, reg) {
		out[name] = true
	}
	for _, refused := range reg.RefusedBy(ns) {
		for _, f := range refused.Capability.Inputs {
			if profile.HoldsCredential(f) {
				out[f.Name] = true
			}
		}
	}
	return out
}

// refusedInput is the refusal of a value for name when a capability this rta refuses
// to run is all that takes it and no profile fills it, nil for every other name.
//
// Asked before a credential is sent to `--secret`: that mapping is refused for an
// input no profile fills, so whoever followed the advice met a second refusal, and
// of an input whose type was added since, "it is a credential" was a guess.
func refusedInput(ns, name string, reg *registry.Registry) *view.Error {
	if profileFillableInputs(ns, reg)[name] {
		return nil
	}
	for _, f := range reg.RefusedBy(ns) {
		if slices.ContainsFunc(f.Capability.Inputs, func(in plugin.Field) bool { return in.Name == name }) {
			return view.Errorf(registry.CodeRefused, "%q is an input of %s, which is refused: %s", name, f.Capability.ID, f.Why()).
				WithHint(registry.UpgradeHint)
		}
	}
	return nil
}

// tunnelledPairs lists the inputs a resolved forward fills, so "why did that
// host appear?" stays answerable from the page describing the connection.
//
// The same property `Config` keys and `$RTA_*` variables already have, and it
// matters more here: those are values an operator typed somewhere, and this is
// one rta computes. An input silently overwritten by the host is the kind of
// thing somebody only discovers by wondering why their `set: host` did nothing.
//
// Sorted by input name so two runs print the same page.
func tunnelledPairs(ns string, reg *registry.Registry) []view.Pair {
	filled := map[string]plugin.EndpointRole{}
	for _, c := range reg.Capabilities() {
		if plugin.Namespace(c.ID) != ns {
			continue
		}
		for _, f := range c.Inputs {
			if f.Endpoint != plugin.EndpointNone && plugin.ProfileFillable(c, f) {
				filled[f.Name] = f.Endpoint
			}
		}
	}
	if !registeredNamespace(ns, reg) {
		// Nothing is said about a declaration nobody read; the card's pin row
		// already names the real problem.
		return nil
	}
	if len(filled) == 0 && plugin.Tunnellable(reg.DeclaredBy(ns)) {
		// Only a capability this rta refuses to run is reached through it. The
		// line is good, and nothing it fills is run here to be listed.
		return nil
	}
	if len(filled) == 0 {
		// A coordinate the plugin cannot be pointed at. Said plainly, because
		// the profile looks complete and the forward would be opened and then
		// used by nothing — the call would reach the plugin's own default.
		return []view.Pair{{Key: "  problem", Value: ns +
			" declares no input a tunnel can fill, so the forward would be opened and ignored"}}
	}
	names := make([]string, 0, len(filled))
	for n := range filled {
		names = append(names, n)
	}
	sort.Strings(names)
	pairs := make([]view.Pair, 0, len(names))
	for _, n := range names {
		pairs = append(pairs, view.Pair{Key: "  fills:" + n, Value: "the forward's " + string(filled[n])})
	}
	return pairs
}

func unknownProfile(cfg config.Config, name string) *view.Error {
	create := "<name>"
	if base, _ := config.SplitRef(name); config.ValidRef(base) {
		create = base
	}
	hint := "no profiles are configured — `rta profile set " + create + " --plugin <plugin> --set <key>=<value>` creates one"
	if listed := profile.Listed(cfg); listed != "" {
		hint = "configured: " + listed
	}
	return view.Errorf("core.profile.unknown", "no profile named %q", name).WithHint(hint)
}

func currentView(cfg config.Config, s profile.Selection, now time.Time) view.View {
	name := s.Name(now)
	if name == "" {
		body := "Nothing switched on — commands run against the base configuration."
		if s.Active != "" {
			// Distinguished from "never switched on", because the operator's
			// question after a command reached the wrong place is "was I still
			// on staging?" and "it lapsed" is the answer.
			body = fmt.Sprintf("%s lapsed — commands run against the base configuration.", s.Active)
		}
		return view.Text{Body: body}
	}
	p, known := cfg.Profiles[name]
	pairs := []view.Pair{{Key: "on", Value: name, Status: view.GradePlain}}
	if !known {
		pairs = append(pairs, view.Pair{Key: view.StatusKey, Status: view.GradeFail,
			Value: "fail — the config has no profile of that name, so a command it could have changed is refused"})
	}
	if p.Note != "" {
		pairs = append(pairs, view.Pair{Key: "note", Value: p.Note, Status: view.GradePlain})
	}
	if known {
		pairs = append(pairs, view.Pair{Key: "covers", Value: strings.Join(p.Namespaces(), ", ")})
	}
	if _, deadline := s.Left(now); deadline {
		pairs = append(pairs, view.Pair{Key: "until", Value: format.When(*s.Until)})
	} else {
		pairs = append(pairs, view.Pair{Key: "until", Value: "no deadline — `rta use --off` ends it"})
	}
	return view.KeyValue{Pairs: pairs}
}

// missingCredentials names what an environment needs and has neither exported
// nor mapped with `secrets:`: the RTA_PROFILE_* variables of its default
// entries, and the "entry input" pairs of its labeled instances, which read no
// variable at all (see credentialPairs) and so can only be mapped.
//
// Only Secret inputs, and only the ones a profile is allowed to fill. An
// environment whose plugins need no credential — or whose credential is
// genuinely optional, like vault's namespace — yields nothing and earns a plain
// "ok".
func missingCredentials(name string, p config.Profile, reg *registry.Registry) (envs, unmapped []string) {
	for _, key := range p.PluginKeys() {
		conn := p.Plugins[key]
		_, instance, _ := config.SplitKey(key)
		for _, f := range profileSecrets(config.PluginNamespace(key), reg) {
			if _, mapped := conn.Secrets[f]; mapped {
				continue
			}
			if instance != "" {
				unmapped = append(unmapped, config.PluginNamespace(key)+"/"+instance+" "+f)
				continue
			}
			env := plugin.ProfileEnvVar(name, f)
			if _, ok := os.LookupEnv(env); !ok {
				envs = append(envs, env)
			}
		}
	}
	sort.Strings(envs)
	sort.Strings(unmapped)
	return envs, unmapped
}

// registeredNamespace answers whether anything in ns was actually registered.
//
// The guard every declaration-dependent row on this card needs. An empty
// answer from a lookup against a namespace nobody registered is not the plugin
// saying no — it is nobody having asked it, and the two argue for opposite
// conclusions. Printing the first for the second tells an operator their
// configuration is wrong when what is wrong is that a rebuilt plugin has not
// been approved yet, which is the ordinary state after `make plugins-install`
// or any upgrade: trust is keyed on the digest, so new bytes register nothing
// until somebody says so.
//
// Both spellings of that mistake shipped here — a `kube:` coordinate reported
// as unusable, and a `secrets:` mapping reported as naming an input the plugin
// does not offer — each under a hint offering to delete the line that was
// right.
func registeredNamespace(ns string, reg *registry.Registry) bool {
	for _, c := range reg.Capabilities() {
		if plugin.Namespace(c.ID) == ns {
			return true
		}
	}
	return false
}

// fenceable reports whether a profile can put an allowlist on f: the inputs it
// may fill that carry a config key, which are the keys `only:` is written
// under — and never a credential, which has no config key and no list.
func fenceable(c plugin.Capability, f plugin.Field) bool {
	return f.Config != "" && !f.Type.Sensitive() && plugin.ProfileFillable(c, f)
}

// profileFlagCompletions is what `--profile <TAB>` offers a capability: the
// targets of the environment that is switched on, and the other environments
// only as `name/`, which a person who means one types into and tabs again.
//
// The refs a call would accept, not just the names: an environment holding
// several connections to this plugin completes as staging/analytics, and as
// bare staging too for a read, which runs on all of them (fanout.go). The
// description carries the connection's own address where the note would repeat
// per instance.
//
// Not every environment's every target. With homelab on, a list that opens with
// a production target is one keystroke from a call against it, and the person
// who switched an environment on has already said where they are working. With
// nothing on, or once a name and a slash are typed, everything is offered.
func profileFlagCompletions(cfg config.Config, c plugin.Capability, active, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	ns := plugin.Namespace(c.ID)
	directive := cobra.ShellCompDirectiveNoFileComp
	var out []cobra.Completion
	for _, name := range cfg.ProfilesFor(ns) {
		p := cfg.Profiles[name]
		refs := profile.InstanceRefs(p, name, ns)
		if c.Safety == plugin.Read && p.Ambiguous(ns) {
			refs = append([]string{name}, refs...)
		}
		inScope := active == "" || name == active || strings.HasPrefix(toComplete, name+"/")
		if !inScope {
			if len(refs) == 1 && refs[0] == name {
				out = append(out, cobra.CompletionWithDesc(name, p.Note))
			} else {
				out = append(out, cobra.CompletionWithDesc(name+"/", p.Note))
				directive |= cobra.ShellCompDirectiveNoSpace
			}
			continue
		}
		for _, ref := range refs {
			desc := p.Note
			if instance := config.RefInstance(ref); instance != "" {
				if _, conn, ok := p.ForInstance(ns, instance); ok {
					desc = connAddress(ns, []plugin.Capability{c}, conn, p.Note)
				}
			}
			out = append(out, cobra.CompletionWithDesc(ref, desc))
		}
	}
	return out, directive
}
