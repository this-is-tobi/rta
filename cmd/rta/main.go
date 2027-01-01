//go:build linux || darwin

// Command rta is the RTA command line.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/app"
	"github.com/this-is-tobi/rta/internal/checkout"
	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	_ "github.com/this-is-tobi/rta/internal/collector"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/tunnel"
)

// version and commit are set by the linker at release time
// (-X main.version=..., -X main.commit=...).
var (
	version = "dev"
	commit  = ""
)

// buildCommit is the revision this binary was built from.
//
// **An unstamped build is not an anonymous one.** The Go toolchain records
// `vcs.revision` in every binary built from a checkout, and rta was throwing
// it away: a `go install` build reported `rta version dev` while carrying the
// exact commit it came from. For a tool whose own argument is that
// authorization must attach to an artifact rather than to a name, being
// unable to say which artifact it is was the wrong way round.
func buildCommit() string {
	if commit != "" {
		return commit
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}

// buildVersion is the version this binary reports, and records as itself.
//
// The same gap as buildCommit's, one field along. `go install …@v0.23.0`
// stamps nothing, so the binary said `rta version dev` while the toolchain
// had written v0.23.0 into its build info as the module version it resolved
// — internal/app's releasedVersion already reads that field to pin a
// scaffolded plugin's SDK, and `--version` was the one reader still ignoring
// it. The cost was not cosmetic: session.SetSelf records this string so the
// doctor can compare an open MCP server's build against the process asking,
// and two go-installed builds of different releases compared as "dev" and
// "dev", which is to say not at all.
//
// A checkout build carries "(devel)" there, which is no version, and keeps
// saying dev; its commit is still reported beside it. A pseudo-version from
// `go install …@main` is kept as it is — long, but exactly which artifact
// this is, which is the whole point.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	return versionFrom(version, info.Main.Version)
}

// versionFrom prefers a linker stamp and falls back to the module version
// the toolchain recorded, unless that is the "(devel)" a checkout build gets.
//
// The module version loses its leading v. A release archive is stamped
// `0.24.0` by GoReleaser and a `go install` of the same tag records
// `v0.24.0`, and session.OtherBuilds compares the two strings as they are:
// left unequal, a doctor run from the archive would report a server started
// from the go-installed binary as a different build of the same release.
func versionFrom(stamp, module string) string {
	if stamp != "dev" {
		return stamp
	}
	if module == "" || module == "(devel)" {
		return stamp
	}
	return strings.TrimPrefix(module, "v")
}

// commandsFor is the command tree that answers line, which is most often one
// capability's and not all of rta's (app.ForLine).
func commandsFor(line []string, reg *registry.Registry, options ...app.RootOption) *cobra.Command {
	return app.NewRoot(reg, buildVersion(), append(options, app.ForLine(line))...)
}

func main() {
	// A plugin started under strict confinement, which this process becomes
	// (pluginhost.ConfineMain) before anything below touches its descriptors.
	if len(os.Args) > 1 && os.Args[1] == pluginhost.ConfineCommand {
		pluginhost.ConfineMain(os.Args[2:])
	}

	// Before anything is started, and the filter of a plugin's environment rests on
	// it: what rta was given is otherwise one system call away from every program.
	pluginhost.BlankStartEnvironment()

	// Before anything reads a secret into this address space. Confinement
	// documented this in two places and it was implemented in none, which is
	// the worst shape a security claim can have.
	pluginhost.HardenSelf()

	// An AI CLI runs `rta hook <cli> <event>` on every event it reports, every
	// tool call an agent makes included, and Copilot CLI waits for it. So it is
	// answered here, before what an ordinary command needs and the receiver
	// does not: the registry, and LoadPlugins, which starts and hashes every
	// installed plugin. The receiver reads the config file on a session start
	// and on no other event.
	if hook.IsReceiver(os.Args[1:]) {
		os.Exit(hook.Receive(os.Args[2:], stdio.Real(), os.Stdout))
	}

	// First, before anything at all: LoadPlugins below may spawn every installed
	// plugin to read its declarations, and what starts a program can hand it
	// os.Stdin without being asked (internal/stdio). Whatever is on fd 0 — an
	// agent's JSON-RPC stream, a passphrase being typed — belongs to rta, and a
	// program that receives it is reading the user's input.
	// Surfaces that need it ask stdio.Real().
	if err := stdio.Claim(); err != nil {
		fmt.Fprintln(os.Stderr, "rta: cannot take standard input:", err)
		os.Exit(1)
	}

	// Before anything makes a call: most of what does, the libraries included,
	// goes out on the transport this sets the proxy of.
	proxyenv.Default()

	// Before anything decides on colour (app.HonourNoColor).
	app.HonourNoColor()

	reg, err := app.NewRegistry()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rta: broken built-in registration:", err)
		os.Exit(1)
	}

	// SIGINT, SIGTERM and SIGHUP cancel ctx, and a command that does not return
	// within a short grace of that is exited without — see app.WatchSignals.
	// Before the plugins load, since loading them is the first thing a
	// signal can find running: one then cancels the load, which ends rta
	// below, and the grace of a command starts at Attach.
	ctx, interrupts := app.WatchSignals(context.Background())

	// Before the plugins, whose sandboxes are decided as they load: the
	// token file and the roster `mcp serve --http` was named are denied to
	// them as rta's own files, and nothing has parsed the command line yet.
	app.ProtectServeFiles(os.Args[1:])

	// The checkout rta was started in, for an input declaring
	// plugin.Field.Checkout: the repository a forge plugin reads, filled from
	// the clone a person or an agent is working in. Read on first use, so a
	// command that resolves no such input opens none of its files; `mcp serve`
	// replaces it with one held to its roots, or with none over HTTP.
	if wd, err := os.Getwd(); err == nil {
		remotes.Set(checkout.Remotes(wd, nil))
	}

	// External plugins, before the command tree is built: cobra materializes
	// one command per capability, so a capability that arrives afterwards has
	// nothing to attach to.
	//
	// A plugin that fails to load is reported and skipped. Exiting instead
	// would mean any third-party binary on $PATH can stop rta from starting,
	// which is a thing a user experiences once and then stops installing
	// plugins over.
	var host *pluginhost.Host
	var problems []error
	reading, cfgErr := app.ReadConfigWhile(func() { host, problems = app.LoadPlugins(ctx, reg, os.Args[1:]) })
	// Asked to stop before the command began, so it is not begun, and what the
	// load did not get to is no problem to report.
	if code, asked := interrupts.AskedToStop(); asked {
		host.CloseAll()
		os.Exit(code)
	}
	app.ReportLoadProblems(os.Stderr, problems, cfgErr, os.Args[1:])
	// Everything else worth knowing about a loaded plugin goes to `rta
	// doctor` instead of here: this runs before every command, and a fact
	// about the installation printed on every command is noise.
	app.SetLoadedPlugins(host.Loaded())
	// And what it found and refused to launch, so a plugin that is installed
	// and silent is visible everywhere plugins are listed rather than only in
	// the line that scrolled past at startup.
	untrusted := host.Untrusted()
	app.SetUntrustedPlugins(untrusted)
	// The other way a plugin is installed and absent: approved, and the
	// launch failed.
	app.SetFailedPlugins(host.Failed())
	// The notice about artifacts found and not run is emitted by the root
	// command's PersistentPreRun rather than here, because it has to know
	// which output format was asked for: a sentence of English above
	// somebody's `-o json` is a line they have to strip out of what they
	// copied off the screen.

	// Resolved after the plugins, because a section is matched to the artifact that
	// registered the namespace and there is nothing to match against until
	// they are loaded. Before the command tree, because every surface reads
	// the same answer and a capability must not discover its own
	// configuration halfway through a run.
	//
	// Problems are not fatal and are not printed here. A config file naming a
	// plugin that is not installed today is an ordinary state — uninstalled,
	// not installed yet, one file shared across machines — and refusing to
	// start over it would make config a liability rather than a convenience.
	// `rta doctor` reports them.
	//
	// A Reading, whose Config is Load's rather than LoadFile's, because this
	// one read is also the tree's: it goes to NewRoot below, which wants
	// RTA_OUTPUT laid over the file and asks the same read every later
	// question of the files (app.WithReading), and nothing between here and
	// there writes the config back.
	//
	// What it did not load with is not said here: it is a warning to a command that goes
	// on without the file and a refusal to one that cannot, and app.Execute, which knows
	// the command, sees to it that it is said once.
	cfg := reading.Config()
	app.SetPluginConfig(pluginconf.Resolve(cfg, reg))

	// Before the command tree, so every renderer — CLI, TUI and help alike —
	// reads the same palette from its first line of output: the one of the
	// environment that is switched on, since nothing of the command line has
	// been read yet. The command that runs paints its own again once its flags
	// are known (the root's PersistentPreRunE), for a `--profile` or a
	// `--no-profile` that says otherwise. Not fatal for the same reason
	// SetPluginConfig's problems are not: a bad hex costs its own field a
	// color, never the run.
	app.ApplyTheme(cfg, profile.Active())

	root := commandsFor(os.Args[1:], reg, app.WithReading(reading, cfgErr))
	interrupts.Attach(root, host.CloseAll)

	err = app.Execute(ctx, root, buildVersion(), buildCommit(), cfgErr)

	// The command returned on its own: no grace applies any more. It waits
	// instead when an exit without the command is already under way, which
	// then ends the process with the status the signal gave it, and until what
	// the command left at work has finished, where that may not be cut. A ^C or a
	// SIGTERM that comes later than this ends rta at once, with what is done below
	// but the plugins, which end by themselves.
	interrupts.Stop()
	// Explicitly, not deferred: os.Exit does not run deferred functions, so a
	// defer here would leave a plugin subprocess behind on every single
	// invocation of rta — including the ones that only printed help.
	host.CloseAll()
	// After the plugins, which may still have been stopping through a forward what a
	// call they were in the middle of had begun.
	tunnel.HangUp()
	// Last of all, since nothing of rta is left once it is another program.
	os.Exit(app.BecomeProgram(root, err, interrupts))
}
