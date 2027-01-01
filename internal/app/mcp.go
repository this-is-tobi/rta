package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	agentcap "github.com/this-is-tobi/rta/builtin/agent"
	grantcap "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/checkout"
	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	grantguard "github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/shellquote"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/tunnel"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newMCPCommand wires the MCP surface: serve (stdio) and install helpers.
func newMCPCommand(reg *registry.Registry, version string, opts *globalOpts) *cobra.Command {
	root := &cobra.Command{
		Use:   "mcp",
		Short: "Expose capabilities to AI agents over the Model Context Protocol",
		RunE:  groupRunE,
	}
	root.AddCommand(newMCPServeCommand(reg, version))
	root.AddCommand(newMCPInstallCommand(reg, opts))
	root.AddCommand(newMCPAddCommand(opts))
	root.AddCommand(newMCPRingCommand(opts))
	return root
}

// normalizeAreas is the areas a command line named as a server and a
// registration both hold them: trimmed, lowercase, each once and sorted. Sorted
// so that the same areas typed in another order are one registration and not a
// change (`rta mcp install` compares the line it would write with the one that
// is there), and so that the start banner and the receipt read alike.
//
// A blank entry stays, as an area nothing owns: `--area "$AREAS"` with the
// variable unset is a mistake a server says it noticed (Options.Problems) and
// an install refuses, and dropping it would serve every area to an operator who
// meant to limit them.
func normalizeAreas(areas []string) []string {
	if len(areas) == 0 {
		return nil
	}
	out := make([]string, len(areas))
	for i, a := range areas {
		out[i] = strings.ToLower(strings.TrimSpace(a))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// emptyAreaFlag refuses an --area that was given and named nothing. pflag reads
// `--area ""` as a list of no values, which is no limit at all: the variable in
// `--area "$AREAS"` that happens to be unset would register, or start, a server
// that lists every area, the reverse of what the flag was typed to do. An
// operator who wants every area leaves the flag out.
func emptyAreaFlag(cmd *cobra.Command, areas []string) *view.Error {
	if cmd.Flags().Changed("area") && len(areas) == 0 {
		return serveUsage("--area names no area",
			"an empty value would list every area, the reverse of limiting them; leave --area out to list them all")
	}
	return nil
}

// completeAreas offers the areas a server can list tools from, each with what
// the plugin that owns it is for. A flag that is repeated is not offered what
// it was already given.
func completeAreas(reg *registry.Registry) cobra.CompletionFunc {
	return func(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		summaries := map[string]string{}
		for _, p := range reg.Plugins() {
			summaries[p.Name] = p.Summary
		}
		given, _ := cmd.Flags().GetStringSlice("area")
		var out []cobra.Completion
		for _, area := range mcp.Areas(reg) {
			if !slices.Contains(given, area) {
				out = append(out, cobra.CompletionWithDesc(area, summaries[area]))
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// serverReady is what readiness asks: that the config reads, and that the
// record can be written.
//
// A config that does not parse does not stop the server, and the capabilities a
// profile could change are refused while it does not (mcp.Options.ProfilesErr).
// That is a server that looks up and answers every agent with a refusal, so it
// is not one to send traffic to: the probe says so, with the file's own reason,
// to whoever describes the pod, and the first read that succeeds (a ConfigMap
// put right) ends it without a restart. load is the server's own reader, so a
// probe every few seconds costs a parse only when the file has changed.
func serverReady(load func() (config.Config, error)) error {
	if _, err := load(); err != nil {
		return fmt.Errorf("the config does not read, so a call to a capability a profile could change is refused: %w", err)
	}
	return recordWritable()
}

// recordWritable is the readiness question, and it is deliberately a write.
//
// What makes this server useful is that every call an agent makes lands in the
// record. A data directory that has gone read-only under it — a detached
// volume, a full disk, a filesystem remounted after an error — leaves a
// process that still accepts connections and still authenticates callers while
// silently failing at the one thing it is for. That is precisely the state
// readiness exists to describe, and it is not visible from a stat: permission
// bits can be perfect on a filesystem that will refuse the next write.
//
// So the probe writes. It costs one create-and-remove of an empty file at
// whatever interval the orchestrator polls, against the alternative of
// reporting ready while the record is being lost.
//
// It also creates the directory, which is not a probe overstepping but the
// only way this question has a useful answer. rta creates the data directory
// lazily, on the first record write — which is the first call an agent makes.
// Without the MkdirAll a freshly started server reports not ready forever: the
// orchestrator withholds traffic, no agent calls, no call creates the
// directory, and nothing ever changes. paths.EnsureData is the one creator,
// so the mode is the same one every other writer would have used.
func recordWritable() error {
	dir, err := paths.EnsureData()
	if err != nil {
		return fmt.Errorf("the data directory could not be created, so nothing an agent does can be recorded (%s): %w", dir, err)
	}
	probe := filepath.Join(dir, ".readyz")
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("the data directory is not writable, so nothing an agent does can be recorded (%s): %w", dir, err)
	}
	_ = f.Close()
	_ = os.Remove(probe)
	// A directory that takes a file is not yet a record that takes an append:
	// something sitting where the record goes, a key gone from beside it. A
	// call that needs a grant is refused in that state (core.record.unwritable),
	// so a server in it is not one to send traffic to either. Only where there
	// is a record to ask about, which keeps a fresh data directory what this
	// probe found it: the first call creates the record, and asking before it
	// would create one here.
	if agentlog.Started() {
		if err := agentlog.Writable(); err != nil {
			return fmt.Errorf("the record of agent calls cannot be written, so a call that needs a grant is refused: %w", err)
		}
	}
	return nil
}

// serveUsage refuses a combination of serve's flags that cannot work as typed,
// as CodeUsage: the same refusal cobra's own flag groups get, rendered in the
// format asked for and exiting 2. They were plain errors, the last of them on
// a command whose every other refusal was coded, so `-o json` got a box of
// prose for exactly the mistakes somebody wiring up a server makes first.
func serveUsage(message, hint string) *view.Error {
	return &view.Error{Code: CodeUsage, Message: message, Hint: hint}
}

// listenFailed is a listener serve could not open. First among the failures
// on purpose (see the bind below), so it names which flag's address it was.
func listenFailed(flag string, err error) *view.Error {
	return view.Errorf("core.mcp.listen", "listening on the %s address: %v", flag, err).
		WithHint("another process may hold the port, or the address is not one of this machine's")
}

// localityGated names what the locality gate hides from a remote caller, for
// `mcp serve --help`: a namespace whose every tool it hides by the namespace's
// name — sys, fs, git — a narrower group by its prefix, net.hosts.*, and any
// other capability by its ID.
//
// Read off RemoteBlocked, the list the --http startup banner prints, which
// reads HostSpecific, the one field the gate reads. The help listed them by
// hand — sys, fs, git, keys.list, "net's host-identity and host-mutation
// calls" — and went on saying so after kv.status, audit.deps and audit.why
// had joined the set: the commit that marks a capability HostSpecific is about
// that capability, and nothing in it sends anyone to this sentence. Derived,
// it also names what an installed plugin declares.
func localityGated(reg *registry.Registry) string {
	hidden := (mcp.Options{Remote: true}).RemoteBlocked(reg)
	gated := map[string]bool{}
	for _, id := range hidden {
		gated[id] = true
	}
	// Every prefix some tool a remote caller keeps sits under. Not a HumanOnly
	// one, which is no tool on any transport — RemoteBlocked leaves those out
	// for the same reason.
	served := map[string]bool{}
	for _, c := range reg.Capabilities() {
		if c.HumanOnly || gated[c.ID] {
			continue
		}
		words := strings.Split(c.ID, ".")
		for i := 1; i < len(words); i++ {
			served[strings.Join(words[:i], ".")] = true
		}
	}
	var names []string
	named := map[string]bool{}
	for _, id := range hidden {
		name, words := id, strings.Split(id, ".")
		for i := 1; i < len(words); i++ {
			if prefix := strings.Join(words[:i], "."); !served[prefix] {
				name = prefix
				if i > 1 {
					name += ".*"
				}
				break
			}
		}
		if !named[name] {
			named[name] = true
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// maxResultCeilingMiB is the most --max-result takes. A result is held several
// times over while it is handled (measured at about sixteen: 100 MB took the
// server to 1.68 GB), so the number an operator may set is bounded by what the
// machine can hold of it.
const maxResultCeilingMiB = 256

// The flags of `mcp serve` that name a file of rta's own, which
// ProtectServeFiles reads before the command line is parsed.
const (
	tokenFileFlag = "token-file"
	operatorsFlag = "operators"
)

// ProtectServeFiles hands paths.Protect the token file and the operator
// roster a command line names, before anything has parsed it.
//
// Before, because of when a plugin's sandbox is decided: main loads the
// plugins first, since the command tree is built from what they declare, and
// the deny set each is resolved under then is the one every relaunch of it
// reuses. Read from cobra's parse, the files would be denied to no plugin at
// all. So they are found here the way outputOnCommandLine finds --output, in
// the spellings pflag takes for a string, --token-file f and
// --token-file=f, the last one winning as it does for pflag, and nothing
// after a bare -- is a flag. A command line that names them on any other
// command is refused by that command; the plugins of that run are denied
// one more file before it stops.
func ProtectServeFiles(args []string) { paths.Protect(serveFilesOnCommandLine(args)...) }

// serveFilesOnCommandLine is the token file and the roster args name, the
// ones not named left out.
func serveFilesOnCommandLine(args []string) []string {
	found := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		for _, flag := range []string{tokenFileFlag, operatorsFlag} {
			if a == "--"+flag && i+1 < len(args) {
				i++
				found[flag] = args[i]
				break
			}
			if v, ok := strings.CutPrefix(a, "--"+flag+"="); ok {
				found[flag] = v
				break
			}
		}
	}
	var files []string
	for _, flag := range []string{tokenFileFlag, operatorsFlag} {
		if f := found[flag]; f != "" {
			files = append(files, f)
		}
	}
	return files
}

func newMCPServeCommand(reg *registry.Registry, version string) *cobra.Command {
	var (
		consentOn     bool
		consentWait   time.Duration
		consentNotify bool
		maxResultMiB  int
		agentName     string
		roots         []string
		areas         []string
		httpAddr      string
		tokenFile     string
		oidcIssuer    string
		oidcAudience  string
		oidcSubjects  []string
		oidcResource  string
		operatorsFile string
		observeAddr   string
		operatorsURL  string
	)
	cmd := &cobra.Command{
		Use:         "serve",
		Annotations: readOnly(outputExempt()),
		Short:       "Serve capabilities as MCP tools, over stdio or HTTP",
		Long: "Serve every registered capability as an MCP tool, over stdio by default" +
			" or over HTTP with --http.\n\n" +
			"One gate, and a grant is it. A capability that only reads this machine" +
			" runs without one. Everything else needs a grant a person issued —" +
			" `rta grant allow` — and that is every capability that changes anything," +
			" every call that names a connection profile, and the reads that leak:" +
			" a secret, or a destination the caller chooses. There is no flag that" +
			" stands in for a grant.\n\n" +
			"Path gate: every path argument must be under a root, including a" +
			" capability's own declared default. The default root is the directory" +
			" the server was started in; widen it with --root, which is repeatable." +
			" A client launches the server, so the option belongs in its registration:" +
			" `rta mcp install <client> --root <dir>`, which takes --consent and" +
			" --max-result the same way." +
			" The gate governs path arguments only: a capability that opens a fixed" +
			" file of its own — `net hosts list` and /etc/hosts — is unaffected," +
			" because that path is never an argument for anyone to send.\n\n" +
			"Areas: --area <name> lists only the tools of the named areas — the first word of a" +
			" tool's name, kv for kv_get — and the handshake names only those. It is repeatable," +
			" and it only narrows: a tool left out is not on this server, so a call naming it is" +
			" an unknown tool, and the gate, the locks and consent are what they were." +
			" `rta mcp install <client> --area <name>` registers it.\n\n" +
			"Locality gate, --http only: capabilities that describe the machine" +
			" this runs on (" + localityGated(reg) + ") are absent from tools/list — a remote caller is" +
			" never this machine. --http also requires --token-file or --oidc-issuer" +
			" (or both), since there is no stdio parent process left to trust instead.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// A signal stops the server the way it always has: the stdio
			// session ends, or the HTTP listener drains inside its own grace,
			// and a clean stop exits 0. No deadline of the command line's
			// cuts that short (ownShutdown).
			ownShutdown()
			cmd.SetErr(mcp.Log(cmd.ErrOrStderr()))
			// Required, not defaulted. Every MCP client on this machine reads
			// the same grant file, so an unnamed server is one that shares
			// every grant with every other client — and, worse, one nobody
			// can stop by name: `rta lock add <name>` matches on the name,
			// and lockdown.match refuses to match an empty one, so the only
			// brake such a server would have is the one on every agent at
			// once (`rta lock add --all`). Defaulting it would pick a name on
			// the operator's behalf and attach their consent to it, which is
			// the one thing a name must not be.
			agentName = strings.TrimSpace(agentName)
			if agentName == "" {
				return view.Errorf("core.mcp.unnamed", "name this agent with --as").
					WithHint("`rta mcp install <client>` writes it for you; by hand it is " +
						"`rta mcp serve --as claude` — the name is what grants are issued to " +
						"and what `rta lock add` freezes")
			}
			if verr := grant.CheckAgent(agentName); verr != nil {
				return verr
			}
			// Both of these are said once, at startup, on stderr — which under
			// a client is the server's log. A flag that silently does nothing
			// is worse than a missing feature: the operator believes they are
			// covered, and the way they find out is by not being asked.
			if consentNotify && !consentOn {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --consent-notify does nothing without --consent, since nothing parks to ring about")
			}
			if consentNotify && !notify.Available() {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: no desktop notifier here, so parked calls will only appear in `rta agent pending`")
			}
			if maxResultMiB < 1 || maxResultMiB > maxResultCeilingMiB {
				return serveUsage(fmt.Sprintf("--max-result is %d MiB, which is not between 1 and %d",
					maxResultMiB, maxResultCeilingMiB),
					"it is the most a result may be before it is withheld: what the server holds of an answer is "+
						"several times its size, so a ceiling is a memory limit, not only a courtesy to the model")
			}
			if consentWait > consent.MaxWait {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --consent-wait is above the ten-minute maximum, so a parked call waits ten minutes and not longer")
			}
			if len(roots) == 0 {
				// The directory the operator started the server in. It is what
				// an MCP client passes as cwd, so it is the project the agent
				// was pointed at — and choosing it by default means the gate
				// is on for everybody rather than for whoever read the flag.
				wd, err := os.Getwd()
				if err != nil {
					return view.Errorf("core.mcp.root",
						"the working directory, the default --root, cannot be read: %v", err).
						WithHint("name the directory an agent may reach with --root")
				}
				roots = []string{wd}
			}
			guard, err := pathguard.New(roots...)
			if err != nil {
				return view.Errorf("core.mcp.root", "%v", err).
					WithHint("a --root is resolved through every symlink in it, and this one could not be")
			}
			// The checkout an input declaring plugin.Field.Checkout is filled
			// from, in place of the one main set: the directory this server was
			// started in, read through the gate every path an agent names goes
			// through, so a checkout outside the roots, or a .git pointing out of
			// them, is one this server does not know of. None over HTTP: the
			// directory a hosted server runs in is nothing the agent at the far
			// end works in, and its repository filled in would answer about
			// another project.
			var served func() []remotes.Remote
			if wd, err := os.Getwd(); err == nil && httpAddr == "" {
				served = checkout.Remotes(wd, func(p string) bool {
					_, verr := guard.Derived("checkout", p)
					return verr == nil
				})
			}
			// The process's own put back when the server returns, which only a
			// server run in-process, by a test, ever outlives.
			previous := remotes.Set(served)
			defer func() { remotes.Set(previous) }()
			if verr := emptyAreaFlag(cmd, areas); verr != nil {
				return verr
			}
			areas = normalizeAreas(areas)
			// The operator's connections, for the tool schema. Loaded through
			// config.Load — the same file every other surface reads — so a
			// profile an agent may name is one the operator wrote. The schema
			// is sent once, so this is a snapshot; what a call actually
			// resolves through is Reload, below.
			//
			// A config that will not parse is not fatal here: the server
			// starts, serves every capability a profile has no say over, and
			// `rta doctor` is where the operator finds out why the rest
			// refuse. Refusing to start would turn a typo in the config into a
			// server that offers nothing, and an agent attached to it into one
			// that reports the whole thing missing. A call to a plugin that
			// profiles may govern is refused while the file is unreadable
			// (mcp.Options.ProfilesErr), because with no snapshot the rule
			// that keeps an unprofiled call off the base connection has
			// nothing to hold; the first read that succeeds lifts it.
			//
			// Through the server's own Loader, which every later read of the
			// file goes through too (Reload, the readiness probe): it reads
			// the files each time and parses them again only when their bytes
			// have changed, and this first read is the parse the next call
			// reuses.
			loader := &config.Loader{}
			profileCfg, cfgErr := loader.Load()
			if cfgErr != nil {
				faultReadBy(cmd, cfgErr).warnThat(cmd, "running on the defaults, and a call to a plugin "+
					"that profiles govern is refused until the config reads")
				profileCfg = config.Config{}
			}
			// Where the file came to read after rta started, what this process loaded
			// its plugins and their settings from is still the defaults.
			faultOf(cmd).warn(cmd)
			// Refused here, by the same function `rta grant allow --agent`
			// uses. A server that accepted a name the grant command rejects
			// could never be granted anything and would say so nowhere — the
			// operator would issue grants that silently never match.
			if verr := grant.CheckAgent(agentName); verr != nil {
				return verr
			}
			if httpAddr == "" && tokenFile != "" {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --token-file does nothing without --http, since nothing is listening for a bearer token to guard")
			}
			if httpAddr == "" && oidcIssuer != "" {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --oidc-issuer does nothing without --http, since nothing is listening for a bearer token to guard")
			}
			if httpAddr == "" && operatorsFile != "" {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --operators does nothing without --http — at this terminal you already are the operator")
			}
			if httpAddr == "" && observeAddr != "" {
				return serveUsage("--observe needs --http",
					"the probes and the counters describe a hosted server — a stdio server has "+
						"no orchestrator asking whether it is ready")
			}
			if oidcIssuer == "" && (oidcAudience != "" || len(oidcSubjects) > 0 || oidcResource != "") {
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: --oidc-audience/--oidc-subject/--oidc-resource do nothing without --oidc-issuer, "+
						"since there is no token to verify them against and no issuer to publish")
			}
			// The HTTP transport's own gate, checked before anything else it
			// needs is built: a caller proves who it is over the wire here,
			// where stdio has only ever had "whoever the operator's shell
			// launched". There is no path through this command that opens the
			// listener without at least one verifier — refusing early says so
			// plainly instead of failing later inside net/http with a less
			// legible error.
			var (
				verifier        auth.TokenVerifier
				ln              net.Listener
				observeLn       net.Listener
				operatorHandler http.Handler
				resource        *mcp.ProtectedResource
			)
			if httpAddr != "" {
				// A parked call needs a person positioned to answer it. Over
				// HTTP that person is an enrolled operator answering through
				// the channel — `rta agent approve <id> --server <name>` — so
				// --consent stands or falls with --operators: without a
				// roster there is still nobody to reach, and a control nobody
				// can exercise must not be allowed to pretend it works (the
				// same rule ConsentNotify follows one flag over).
				if consentOn && operatorsFile == "" {
					return serveUsage("--consent over --http needs --operators",
						"a parked call waits for a person, and enrolled operators answering with "+
							"`rta agent approve --server` are the only people positioned to; see "+
							"docs/30-boundary/66-operators.md")
				}
				if tokenFile == "" && oidcIssuer == "" {
					return serveUsage("serving over --http needs --token-file or --oidc-issuer",
						"one of them verifies who is calling — over HTTP there is no parent "+
							"process whose launch vouches for it")
				}
				// Bound before anything else that follows does real I/O of its
				// own — reading the token file, an OIDC discovery round trip to
				// a remote issuer — so a taken port or a bad address is always
				// the first thing an operator sees, never a wait behind a slow
				// or unresponsive issuer. The banner below then reports the
				// address actually bound, which is the real one rather than the
				// ":0" an operator or a test asked for.
				var err error
				ln, err = (&net.ListenConfig{}).Listen(cmd.Context(), "tcp", httpAddr)
				if err != nil {
					return listenFailed("--http", err)
				}
				// net/http's Serve always closes the listener it is handed, so
				// this is a no-op on the path that reaches it below — it exists
				// for every path that returns before then, once the bind above
				// has already succeeded.
				defer func() { _ = ln.Close() }()
				if observeAddr != "" {
					// Bound here for the same reason the MCP listener is: a
					// taken port should be the first thing an operator sees,
					// not something discovered after an OIDC round trip. It is
					// a hard failure rather than a warning — an operator who
					// asked for probes and silently got none would find out
					// from an orchestrator that never marked the pod ready.
					observeLn, err = (&net.ListenConfig{}).Listen(cmd.Context(), "tcp", observeAddr)
					if err != nil {
						return listenFailed("--observe", err)
					}
					defer func() { _ = observeLn.Close() }()
				}
				var verifiers []auth.TokenVerifier
				if tokenFile != "" {
					tokens, groupReadable, err := mcp.LoadTokenFile(tokenFile)
					if err != nil {
						return view.Errorf("core.mcp.tokenfile", "reading --token-file: %v", err).
							WithHint("one `label token` pair per line, readable by you alone")
					}
					if groupReadable {
						fmt.Fprintf(cmd.ErrOrStderr(),
							"rta: %s is group-readable — anyone in that group can authenticate as every label it holds\n",
							tokenFile)
					}
					verifiers = append(verifiers, mcp.StaticTokenVerifier(tokens))
				}
				if oidcIssuer != "" {
					if oidcAudience == "" {
						return serveUsage("an --oidc-issuer needs --oidc-audience",
							"a token is accepted only when it was issued for this server, and the "+
								"audience is how the issuer says so")
					}
					if len(oidcSubjects) == 0 {
						return serveUsage("an --oidc-issuer needs at least one --oidc-subject",
							"an issuer and audience alone identify an application, not a person")
					}
					// Required, not defaulted, for the reason --operators-url
					// is: a client finds the issuer through this URL, and
					// nothing this process can observe — the bind address, a
					// Host header a relay or a cache controls — is trustworthy
					// to derive it from; a forged one would send clients to
					// somebody else's login page. And required rather than
					// optional, because without it an OAuth client meets a
					// wall that never says where to log in, and the operator
					// who skipped a warning would have a server nobody can use
					// and no sign of why. Checked before discovery, so the
					// refusal is about the command line, never the network.
					if oidcResource == "" {
						return serveUsage("an --oidc-issuer needs --oidc-resource",
							"the exact URL MCP clients are configured with for this server, such as "+
								"https://rta.example.com: rta publishes it with the issuer at "+
								"/.well-known/oauth-protected-resource, which is how an OAuth client finds where to log in")
					}
					var verr *view.Error
					if resource, verr = mcp.NewProtectedResource(oidcResource, oidcIssuer); verr != nil {
						return serveUsage(verr.Message, verr.Hint)
					}
					oidcVerifier, err := mcp.OIDCVerifier(cmd.Context(), oidcIssuer, oidcAudience, oidcSubjects, cmd.ErrOrStderr())
					if err != nil {
						return view.Errorf("core.mcp.oidc", "reaching the --oidc-issuer: %v", err).
							WithHint("the issuer's discovery document is read at startup, so it has to " +
								"answer from here")
					}
					verifiers = append(verifiers, oidcVerifier)
				}
				verifier = mcp.Compose(cmd.ErrOrStderr(), verifiers...)
				if operatorsFile != "" {
					// The canonical URL is required, not defaulted: it is the
					// identity every operator signature is checked against, and
					// nothing this process can observe — not the bind address,
					// not a Host header a relay would forge — is trustworthy to
					// derive it from. The operators' remotes.yaml and this flag
					// must carry the same string; that agreement is the
					// anti-relay binding.
					if operatorsURL == "" {
						return serveUsage("an --operators roster needs --operators-url",
							"the exact URL operators put in their remotes.yaml, signed into every "+
								"operator request so a call meant for this server verifies nowhere else")
					}
					canonical, verr := operator.CanonicalServerURL("--operators-url", operatorsURL)
					if verr != nil {
						// A value the flag cannot take, so the command line's
						// refusal, with the operator package's own words.
						return serveUsage(verr.Message, verr.Hint)
					}
					// The guard's bound URL and this flag must agree, or every
					// remote issuance dies on a binding mismatch the operator
					// cannot see from their end. Checked here, where the person
					// who can fix it is watching the process start.
					if grantguard.Remote() {
						if bound := grantguard.BoundServer(); bound != canonical {
							return view.Errorf("core.mcp.guard.mismatch",
								"the --operators-url is %q but this machine's guard is bound to %q",
								canonical, bound).
								WithHint("remote issuance would refuse every grant; re-enroll the guard " +
									"with --url " + canonical + ", or fix the flag")
						}
					}
					roster, groupReadable, err := operator.LoadRoster(operatorsFile)
					if err != nil {
						return view.Errorf("core.mcp.operators", "reading --operators: %v", err).
							WithHint("one line per operator, the one `rta operator status` prints on their machine")
					}
					// A warning and not a refusal: adding an operator to the
					// roster without re-enrolling the guard leaves a server
					// worth starting (revocation and listing still work), but
					// a key the roster demoted or rotated keeps grant-signing
					// trust until the guard is re-enrolled, and this startup
					// line is the only place that drift can surface.
					if grantguard.Remote() && !grantguard.RemoteMatches(roster.Entries()) {
						fmt.Fprintf(cmd.ErrOrStderr(),
							"rta: the guard's signing set no longer matches %s's role=full keys — "+
								"re-run `rta grant guard remote` so demoted or rotated keys lose grant-signing trust\n",
							operatorsFile)
					}
					if groupReadable {
						fmt.Fprintf(cmd.ErrOrStderr(),
							"rta: %s is group-readable — it holds no secret, but anyone who can also write it can enroll themselves\n",
							operatorsFile)
					}
					operatorHandler = mcp.NewOperatorHandler(mcp.OperatorConfig{
						Roster:  roster,
						URL:     canonical,
						Version: version,
						Agent:   agentName,
						Stderr:  cmd.ErrOrStderr(),
						// The mutation verbs, out of builtin/grant and
						// builtin/agent — wired here and not imported inside
						// internal/mcp, so that "this server prepares and
						// revokes grants, and answers consent, for its
						// operators" is a line somebody typed, the way
						// Secrets: kv.Reveal is below. Preparation
						// additionally requires the machine's guard in remote
						// mode, checked per call.
						Prepare: grantcap.PrepareRemote(agentName, reg.Capabilities, reg.Artifact, reg.RefusedBy),
						LetsOn:  grantcap.LetsOnRemote(reg.Capabilities, reg.Artifact, reg.RefusedBy),
						Revoke:  grantcap.RevokeRemote(agentName, reg.Capabilities),
						Pending: agentcap.PendingRemote(agentName),
						Answer:  agentcap.AnswerRemote(agentName),
						// The build each grant on the roster is bound to is
						// judged against this server's plugins, since the
						// operator reading it cannot see them.
						Artifact: reg.Artifact,
						Consent:  consentOn,
					})
					rows := make([]string, 0, len(roster.Operators()))
					for _, o := range roster.Operators() {
						rows = append(rows, o.String())
					}
					fmt.Fprintf(cmd.ErrOrStderr(),
						"rta: operator channel at /operator/v1 as %s, enrolling %s\n",
						canonical, strings.Join(rows, ", "))
				}
			}
			sessionID := agentsession.NewID()
			// Presence is recorded at the handshake, not at start, and
			// removed on every exit path below: a server nobody ever spoke
			// to is not an agent, and a file left behind by a crash is
			// one session.List does not show.
			defer func() { _ = agentsession.End(sessionID) }()
			// The heartbeat that makes this server count as open. Started
			// with the server and stopped with it, so a crash stops the
			// beating too — which is the whole signal. Its own goroutine
			// rather than something hung off a call, because a server that
			// is attached and idle is exactly the state presence exists to
			// show.
			beat := time.NewTicker(agentsession.Beat)
			defer beat.Stop()
			go func() {
				for range beat.C {
					_ = agentsession.Touch(sessionID)
				}
			}()
			// What this server is held to from its start, for its presence record,
			// filled below as the server is made: a client connects when it likes,
			// over HTTP days later, and by then the guard may be another one.
			var plugins map[string]string
			var startedUnder string
			serving, stopServing := context.WithCancel(cmd.Context())
			defer stopServing()
			opts := mcp.Options{
				Agent:   agentName,
				Session: sessionID,
				Stderr:  cmd.ErrOrStderr(),
				Connected: func(client string) {
					wd, _ := os.Getwd()
					if err := agentsession.Start(agentsession.Record{
						ID: sessionID, Agent: agentName, Client: client, Since: time.Now(),
						PID: os.Getpid(), Dir: wd, Ledger: agentlog.Path(),
						Version: version, Consent: consentOn, Roots: guard.Roots(),
						Plugins: plugins, Guard: startedUnder, Holds: pluginhost.Holds(),
					}); err != nil {
						fmt.Fprintln(cmd.ErrOrStderr(), "rta: could not record this session:", err)
					}
				},
				Consent:       consentOn,
				ConsentWait:   consentWait,
				ConsentNotify: consentNotify,
				MaxResult:     maxResultMiB << 20,
				Origin:        reg.Origin,
				Config:        pluginConfig.For,
				ConfigSection: pluginConfig.Section,
				Withheld:      pluginConfig.Withheld,
				Displaced:     pluginConfig.Displaced,
				Profiles:      profileCfg,
				ProfilesErr:   cfgErr,
				// The schema above is a snapshot; what a call resolves through
				// is the file as it is now, so an environment the operator
				// edits takes effect without a restart — and the grant they
				// issue against it is compared to the same connection it will
				// reach. A read that fails answers the last read that
				// succeeded, not no profiles: an empty set lifted the rule
				// that keeps a call that names none off the base connection
				// (mcp.Options.Reload). Every file is read for every call; a
				// parse is reused only for the bytes it was made from
				// (config.Loader).
				Reload: loader.Load,
				// The store, opened from this server's own environment and
				// never by prompting. Wired here and not inside internal/mcp so
				// that "this server may read the operator's store" is a line
				// somebody typed rather than a transitive import.
				//
				// The reader that words a refusal for the operator: the bridge
				// never hands it to an agent, and the record's note is where the
				// operator reads it (kv.RevealForServer).
				Secrets:   kv.RevealForServer,
				Untrusted: untrustedNames(),
				Paths:     guard,
				Remote:    httpAddr != "",
				Areas:     areas,
				// A signal cancels the calls in flight, which the SDK leaves
				// running (Options.Shutdown), and so does a listener that breaks.
				Shutdown: serving,
			}
			// A machine that requires a repository policy and finds none
			// refuses grants already (grant.Ceiling fails closed); the read
			// tier — the whole default surface — served anyway, with one
			// stderr line nobody reads. The documented behaviour is "a
			// server that refuses to start", and now it is.
			if _, verr := grant.Ceiling(); verr != nil {
				return verr
			}
			plugins, startedUnder = pluginsOffered(reg, opts.Offered(reg)), grantguard.Standing()
			server := mcp.NewServer(reg, version, opts)
			// Logs must go to stderr: stdout is the protocol channel over
			// stdio, and a banner on the wire over HTTP would be a client
			// speaking to a server that has not accepted the connection yet.
			if httpAddr != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "rta mcp server listening on http://%s\n", ln.Addr())
				fmt.Fprintln(cmd.ErrOrStderr(),
					"rta: every request needs a bearer token; TLS is not this process's job — "+
						"put a reverse proxy, ingress or service mesh in front of it")
				// The URL a client is configured with is the one string here a
				// person has to copy somewhere else, and a client compares it to
				// the document verbatim, so it is printed exactly, beside where
				// the proxy has to let the document through.
				if resource != nil {
					fmt.Fprintf(cmd.ErrOrStderr(),
						"rta: configure MCP clients with exactly %s — an OAuth client finds %s as the issuer at %s\n",
						resource.URL(), oidcIssuer, resource.MetadataURL())
				}
				if exposedBind(ln.Addr()) {
					fmt.Fprintln(cmd.ErrOrStderr(),
						"rta: that address answers to other machines — every peer on the network can try "+
							"the bearer wall, and the tokens they present cross the wire in the clear; "+
							"bind 127.0.0.1 unless a TLS proxy stands in front")
				}
			} else {
				fmt.Fprintln(cmd.ErrOrStderr(), "rta mcp server listening on stdio")
			}
			// Said out loud rather than left to be discovered from a refusal:
			// an operator who needs a wider root should learn it here, not
			// from an agent reporting that a file it can see does not exist.
			fmt.Fprintf(cmd.ErrOrStderr(), "path arguments confined to: %s\n",
				strings.Join(guard.Roots(), ", "))
			for _, line := range unreadableRoots(guard.Roots()) {
				fmt.Fprintln(cmd.ErrOrStderr(), "rta:", line)
			}
			// What --area left a client with, counted from the same list the
			// server registered its tools from, so that the number said here is
			// the number the client is sent.
			if len(areas) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "areas offered: %s (%s); every other area is absent from tools/list\n",
					strings.Join(areas, ", "), format.Count(len(opts.Offered(reg)), "tool", "tools"))
			}
			// The record and the session, named at the start: a server
			// writing to one data directory while the TUI reads another is
			// the first thing to rule out when nothing shows up, and it is
			// only visible if both sides say which file they mean.
			fmt.Fprintf(cmd.ErrOrStderr(), "record: %s (session %s)\n", agentlog.Path(), sessionID)
			// A server killed outright leaves its port-forwards running where
			// the platform has no parent-death signal for them (macOS), and a
			// listener into the cluster nobody watches is found here, by the
			// next server to start, and stopped.
			if n := tunnel.ReapOrphans(); n > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "rta: stopped %s a previous server was killed without closing\n",
					format.Count(n, "port-forward", "port-forwards"))
			}
			// What Remote hides, named rather than left for an agent to notice
			// as a shorter tool list: see plugin.Capability.HostSpecific.
			if blocked := opts.RemoteBlocked(reg); len(blocked) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "rta: remote transport hides %d capabilities that describe this machine: %s\n",
					len(blocked), strings.Join(blocked, ", "))
			}
			// The ceiling, said out loud for the same reason the roots are.
			//
			// It matters more here than anywhere else, because this is the one
			// context where the operator did not choose the working directory:
			// a client launches rta from wherever it likes, and the repository
			// policy is found by walking up from there. A team can commit
			// .rta-policy.yaml, wire up a client that starts in $HOME, and get
			// no ceiling at all — with nothing anywhere saying so.
			fmt.Fprintln(cmd.ErrOrStderr(), "rta:", ceilingLine())
			// An allowlist entry that authorizes nothing is indistinguishable
			// from one the operator chose not to write: the capability is
			// simply absent, and the agent reports only that the tool does not
			// exist. Said here because the operator is present here, and is
			// the only one who can act on it.
			for _, p := range opts.Problems(reg) {
				fmt.Fprintln(cmd.ErrOrStderr(), "rta:", p)
			}
			if httpAddr != "" {
				// Bearer-authenticated and cross-origin-protected inside
				// Serve, unconditionally — see internal/mcp/remote.go.
				var observeHandler http.Handler
				if observeLn != nil {
					observeHandler = mcp.NewObserveHandler(mcp.ObserveConfig{
						Verifier: verifier,
						Ready:    func() error { return serverReady(loader.Load) },
						Metrics:  func() (string, error) { return agentcap.Exposition(reg.Artifact) },
					})
					fmt.Fprintf(cmd.ErrOrStderr(),
						"observing on %s: /livez /readyz /healthz open, /metrics behind the same bearer check\n",
						observeLn.Addr())
				}
				err = mcp.Serve(cmd.Context(), server, ln, mcp.RemoteOptions{
					Verifier: verifier, Stderr: cmd.ErrOrStderr(),
					Operator:        operatorHandler,
					Stop:            stopServing,
					Resource:        resource,
					ObserveListener: observeLn,
					ObserveHandler:  observeHandler,
				})
			} else {
				// fd 0 here is the agent's request stream. main() has already
				// taken it away from anything this process launches — it had
				// to, since plugins are spawned during startup, long before
				// this runs — so what is left to do is ask for it back.
				ctx, unread := context.WithCancel(cmd.Context())
				defer unread()
				err = mcp.Run(ctx, server, &sdk.IOTransport{
					Reader: mcp.LimitRequests(stdio.Real()),
					Writer: toClient{stdio.Writer(cmd.OutOrStdout()), unread},
				}, 0, cmd.ErrOrStderr())
			}
			// Client hang-up and ctrl-c are clean shutdowns, not failures.
			// The SDK does not expose a sentinel for the session-closing error
			// (it wraps EOF in a plain fmt error), hence the string match.
			// Serve already returns nil on its own clean shutdown path, so
			// this is stdio-specific in practice and harmless otherwise.
			if err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) ||
				strings.Contains(err.Error(), "server is closing") {
				return nil
			}
			return view.AsError(err, "core.mcp.transport")
		},
	}
	// Required. The name is the operator's own word, written where they wire
	// the client up, and trusted exactly as much as --root beside it — but
	// without one every MCP client on the machine is a single principal
	// sharing one grant file, and no lock can name it.
	cmd.Flags().StringVar(&agentName, "as", "",
		"name this agent — required; grants are issued to it and `rta lock add` freezes it")
	cmd.Flags().StringSliceVar(&roots, "root", nil,
		"directory a caller may name in a path argument (repeatable; default: the working directory)")
	cmd.Flags().StringSliceVar(&areas, "area", nil,
		"list only the tools of this area, the first word of a tool's name (repeatable; default: every area)")
	cmd.Flags().StringVar(&httpAddr, "http", "",
		"serve over HTTP instead of stdio, listening on this address (e.g. 127.0.0.1:8443) — "+
			"TLS and network exposure are the operator's job, not this flag's")
	cmd.Flags().StringVar(&observeAddr, "observe", "",
		"serve liveness, readiness and Prometheus counters on this second address (e.g. 127.0.0.1:9090) — "+
			"never the --http one: probes answer without a credential, /metrics needs the same bearer token MCP does")
	cmd.Flags().StringVar(&tokenFile, tokenFileFlag, "",
		"bearer tokens allowed to connect, one \"label token\" pair per line; required with --http "+
			"unless --oidc-issuer is set")
	cmd.Flags().StringVar(&oidcIssuer, "oidc-issuer", "",
		"issuer URL of the OpenID Connect provider bearer tokens are verified against; required with --http "+
			"unless --token-file is set")
	cmd.Flags().StringVar(&oidcAudience, "oidc-audience", "",
		"required audience (\"aud\" claim) for tokens verified against --oidc-issuer; the --oidc-resource "+
			"URL, put there by the issuer's audience mapper, binds a token to this server alone")
	cmd.Flags().StringSliceVar(&oidcSubjects, "oidc-subject", nil,
		"subject (\"sub\" claim) allowed to authenticate (repeatable); required with --oidc-issuer, "+
			"since an issuer and audience alone name an application, not a person")
	cmd.Flags().StringVar(&oidcResource, "oidc-resource", "",
		"this server's URL, exactly as MCP clients are configured with it (e.g. https://rta.example.com); "+
			"required with --oidc-issuer — published with the issuer at /.well-known/oauth-protected-resource "+
			"so an OAuth client finds where to log in, and never derived from the bind address")
	cmd.Flags().StringVar(&operatorsFile, operatorsFlag, "",
		"operator public keys allowed to manage this server remotely, one \"label base64-pubkey\" "+
			"per line (`rta operator status` prints yours); mounts /operator/v1 beside the MCP endpoint")
	cmd.Flags().StringVar(&operatorsURL, "operators-url", "",
		"this server's canonical URL, exactly as operators write it in remotes.yaml; required with "+
			"--operators — it is signed into every operator request, so a call meant for this server "+
			"verifies nowhere else")
	// Off by default, and the default is the important half: a call parked
	// in a server nobody is watching is worse than a refusal.
	cmd.Flags().BoolVar(&consentOn, "consent", false,
		"ask instead of refusing when a call needs a grant nobody issued — you answer with `rta agent approve`")
	cmd.Flags().Var(durationInto(&consentWait, consent.DefaultWait), "consent-wait",
		"how long a parked call waits for your answer before it is refused, such as 90s or 5m")
	cmd.Flags().BoolVar(&consentNotify, "consent-notify", false,
		"also ring this machine's desktop notification when a call is parked")
	cmd.Flags().IntVar(&maxResultMiB, "max-result", plugin.DefaultResultLimit>>20,
		"the most a result may be, in MiB, before it is withheld and the caller told how to ask for less")
	completeDirs(cmd, "root")
	completeFiles(cmd, tokenFileFlag, operatorsFlag)
	completeFlag(cmd, "area", completeAreas(reg))
	return cmd
}

// toClient is what a stdio server writes its answers to, and ends the session at the first that
// nobody reads.
//
// A client that is gone has closed the server's input as well, unless another program has the
// other end of that too, as one that the client started may: then no end of file ever comes.
// The first answer after that ended rta there and then (SIGPIPE), and left the kubectl of every
// call in flight.
type toClient struct {
	io.WriteCloser
	unread context.CancelFunc
}

func (c toClient) Write(p []byte) (int, error) {
	n, err := c.WriteCloser.Write(p)
	if err != nil {
		c.unread()
	}
	return n, err
}

// pluginsOffered is the external plugins behind the capabilities a server
// offers, by namespace, each with the digest of its build.
//
// The offered ones, because an --area that leaves a plugin out leaves no tool a
// later build of it could change. A build of `rta plugin dev` is left out too:
// that run is for it, and it is not the installed one's build gone stale.
func pluginsOffered(reg *registry.Registry, offered []plugin.Capability) map[string]string {
	out := map[string]string{}
	for _, c := range offered {
		ns := grant.Namespace(c.ID)
		if origin, _ := reg.Origin(ns); origin.External() && !origin.Dev {
			out[ns] = origin.Digest
		}
	}
	return out
}

// ceilingLine describes the team ceiling in one line for the startup banner.
//
// A failure to load is reported rather than swallowed: a policy that cannot be
// parsed already stops every grant from loading, and an operator watching this
// server start is the person who can fix it.
func ceilingLine() string {
	ceiling, verr := grant.Ceiling()
	if verr != nil {
		return "team policy: " + verr.Message
	}
	if ceiling.Empty() {
		return "team policy: none in force (searched up from " + ceiling.SearchedFrom + ")"
	}
	return "team policy: " + ceiling.Where()
}

// unreadableRoots is what the startup banner says of each root this server
// cannot open as the root a bounded read opens (pathguard's Bounds), with
// the fix: nothing for a root it can.
//
// **A root is opened for reading, and search permission alone is not
// enough.** os.Root opens a directory O_RDONLY, so a root whose mode is --x
// — searchable, not readable, which a path walked by name through it never
// needed — refuses every read bounded under it, which is every path a
// built-in opens there: fs.tree and fs.hash answering permission denied, git
// walking up past the root it could not look into and refused as outside,
// call after call, to an agent that can only report it. A plugin opens its
// paths by name in its own process and is not held to this, and a path
// under a readable root inside this one is opened through that root, so the
// line says what the built-ins cannot do rather than that every path under
// it is refused. The operator starting the server is the one who can change
// the mode, and this is where they are present. Said once, and the server
// serves the rest: a root that cannot be read costs the paths under it, and
// refusing to start would cost every capability that reads no path at all.
// A directory under a root with the same mode is met only by a call that
// walks through it, and is refused by that call.
func unreadableRoots(roots []string) []string {
	var lines []string
	for _, r := range roots {
		root, err := os.OpenRoot(r)
		if err == nil {
			_ = root.Close()
			continue
		}
		fix := "name a directory this server can open with --root"
		switch {
		case errors.Is(err, syscall.EACCES):
			fix = "make it readable to the user this server runs as — `chmod u+r " + shellquote.Arg(r) +
				"` when it is theirs — or " + fix
		case errors.Is(err, syscall.EPERM) && runtime.GOOS == "darwin":
			// Not the mode: macOS refuses a protected folder, Documents or
			// Desktop among them, to an app its privacy settings have not
			// allowed, and chmod changes nothing there.
			fix = "macOS refuses it to the app that started this server: allow that app the folder " +
				"under Privacy & Security in System Settings, or " + fix
		}
		// The system's reason alone, the root being named already.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		lines = append(lines, fmt.Sprintf("the root %s cannot be read (%v), so no built-in can open a path "+
			"through it; %s", r, err, fix))
	}
	return lines
}
