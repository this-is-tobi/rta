package app

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Registering rta with an MCP client, and the line it will not cross.
//
// **rta does not write another tool's config file.** Where a client ships its
// own command for editing its own configuration, rta runs that; where it does
// not, rta prints exactly what to add and where, and stops. Three reasons, and
// the first is the one that decides it:
//
//   - This is the file that grants an agent access to the operator's secrets.
//     A product whose entire argument is that consent should be visible and
//     deliberate has no business writing itself into five agents' permission
//     files unattended.
//   - These files hold things rta must not touch. VS Code's mcp.json is JSONC
//     — the one on the machine this was written on carries the operator's own
//     comments and an API key in a header — so a parse-and-rewrite would
//     destroy comments at best and mishandle a credential at worst.
//   - A config format changes when its client changes, not when rta does. The
//     same reasoning keeps `plugins/kube` shelling out to kubectl rather than
//     linking client-go: the tool that owns the format is the
//     one that stays correct.
//
// A client's own command has the same property in the other direction — it
// cannot go stale, because it ships with the thing it configures.
//
// Reading is not writing. The files are opened to find out what is registered
// (so a second install can say "nothing to do", or replace what differs through
// the client's own remove and add), and never to change them.

// serveOptions are the options of `rta mcp serve` that a registration can
// carry, which is the only place an operator can put them: the client launches
// the server, so a flag that is not in the registered line is a flag that is
// not set.
//
// Consent is on for a registration unless --no-consent says otherwise, and the
// rest are off. Nothing here widens what a registered agent can reach — consent
// asks where a refusal was, a root narrows or moves a gate that is on, and an
// area takes tools off the list the client is sent.
//
// Consent on, for a server `rta mcp install` registers and not for one
// `rta mcp serve` starts: a registration is a stdio server on the machine of
// the person who just made it, and with consent off the loop the product is
// for — an agent is refused, the person allows it, the agent retries — had no
// answer on any screen but a shell, typing back a grant read out of the
// agent's chat. A parked call waits at most --consent-wait and is refused
// after it, so nobody watching costs a refusal later, never a call let
// through. A server started by hand, or over --http for a team, may have
// nobody watching, and keeps its own default, off.
type serveOptions struct {
	consent       bool
	consentNotify bool
	consentWait   time.Duration
	maxResultMiB  int
	maxResultSet  bool
	roots         []string
	areas         []string
}

// serveArgs is the argv every client ends up launching. `--as` is not
// decoration: without it every MCP client on the machine is one principal, so
// a grant issued while talking to one authorizes all the others. The operator
// typed the client's name, so the name is theirs.
func serveArgs(as string, o serveOptions) []string {
	args := []string{"mcp", "serve", "--as", as}
	if o.consent {
		args = append(args, "--consent")
	}
	if o.consentNotify {
		args = append(args, "--consent-notify")
	}
	if o.consentWait > 0 {
		args = append(args, "--consent-wait", durationFlag(o.consentWait))
	}
	if o.maxResultSet {
		args = append(args, "--max-result", strconv.Itoa(o.maxResultMiB))
	}
	for _, r := range o.roots {
		args = append(args, "--root", r)
	}
	for _, a := range o.areas {
		args = append(args, "--area", a)
	}
	return args
}

// smokeTest is the first call to suggest once a client has been restarted: the
// host overview, which every default registration offers, and, for one limited
// to areas that leave it out, no tool in particular, since naming one the server
// does not list would send the person to a failure that is the registration
// working.
func (o serveOptions) smokeTest() string {
	if len(o.areas) > 0 && !slices.Contains(o.areas, "sys") {
		return "ask it which rta tools it has"
	}
	return "ask it to call sys_overview"
}

// durationFlag spells a wait the way a person types one, which pflag reads
// back to the same value.
func durationFlag(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d%time.Minute == 0:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d%time.Second == 0:
		return strconv.Itoa(int(d/time.Second)) + "s"
	}
	return d.String()
}

// validate refuses the combinations `rta mcp serve` would only warn about, or
// fail on at the first call: this is typed once, and its answer is a line in
// another tool's configuration that is read months later, with no terminal
// to say what is wrong with it.
func (o serveOptions) validate() *view.Error {
	if o.maxResultSet && (o.maxResultMiB < 1 || o.maxResultMiB > maxResultCeilingMiB) {
		return serveUsage(fmt.Sprintf("--max-result is %d MiB, which is not between 1 and %d",
			o.maxResultMiB, maxResultCeilingMiB),
			"it is the most a result may be before it is withheld: what the server holds of an answer is "+
				"several times its size, so a ceiling is a memory limit, not only a courtesy to the model")
	}
	if o.consentNotify && !o.consent {
		return serveUsage("--consent-notify needs --consent",
			"nothing parks to ring about without it: a call that needs a grant is refused, not held")
	}
	if o.consentWait > 0 && !o.consent {
		return serveUsage("--consent-wait needs --consent",
			"it bounds how long a parked call waits, and without --consent no call is parked")
	}
	if o.consentWait > consent.MaxWait {
		return serveUsage("--consent-wait is above the ten-minute maximum",
			"past a couple of minutes the agent's own request has timed out; a parked call waits ten minutes at most")
	}
	return nil
}

// withRoots resolves each root to an absolute path and asks the same question
// `rta mcp serve` asks at start, so a root that would stop the server is
// refused here instead. Absolute because the client launches the server from
// wherever it was started, and a relative root registered today means a
// different directory in every other one.
func (o serveOptions) withRoots(roots []string) (serveOptions, *view.Error) {
	o.roots = nil
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			return o, view.Errorf("core.mcp.root", "--root %q: %v", r, err)
		}
		// A registration is typed once and read months later, by a server no
		// terminal is attached to: a root that is a typo is a gate that
		// silently refuses everything the operator meant it to reach.
		if info, err := os.Stat(abs); err != nil || !info.IsDir() {
			return o, view.Errorf("core.mcp.root", "--root %s is not a directory that exists", abs).
				WithHint("name the directory an agent may reach; the server resolves it when it starts")
		}
		o.roots = append(o.roots, abs)
	}
	if len(o.roots) == 0 {
		return o, nil
	}
	if _, err := pathguard.New(o.roots...); err != nil {
		return o, view.Errorf("core.mcp.root", "%v", err).
			WithHint("a --root is resolved through every symlink in it, and this one could not be")
	}
	return o, nil
}

// withAreas holds the areas a registration is limited to, each lowercase, once
// and sorted, and refuses one this rta has no tool in.
//
// Strict here and lenient at `rta mcp serve`, on purpose. A typo typed now has a
// terminal to say so and a name to suggest, and the same typo in a registration
// leaves an agent a short list and a stderr line that only the client's log
// shows. Against this machine's registry, so an area a plugin supplies is one
// the plugin has to be installed for: the server serving the line on another
// machine may lack it, and says so at its start (mcp.Options.Problems).
func (o serveOptions) withAreas(reg *registry.Registry, areas []string) (serveOptions, *view.Error) {
	o.areas = normalizeAreas(areas)
	known := mcp.Areas(reg)
	var unknown, listed []string
	for _, a := range o.areas {
		if !slices.Contains(known, a) {
			unknown = append(unknown, a)
			listed = append(listed, plugin.ListedName(a))
		}
	}
	if len(unknown) == 0 {
		return o, nil
	}
	verr := view.Errorf("core.mcp.area", "--area %s %s", strings.Join(listed, ", "),
		format.Plural(len(unknown), "is not an area rta has a tool in", "are not areas rta has a tool in"))
	if len(unknown) == 1 {
		if guess := near.Word(unknown[0], known); guess != "" {
			return o, verr.WithHint("did you mean " + guess + "? the areas are " + strings.Join(known, ", "))
		}
	}
	return o, verr.WithHint("the areas are " + strings.Join(known, ", ") +
		"; an area is the first word of a tool's name, kv for kv_get")
}

// pairs describes the options that are set, for a receipt: what each one
// does, in the words the operator used to turn it on.
func (o serveOptions) pairs() []view.Pair {
	var out []view.Pair
	if o.consent {
		how := "a call that needs a grant waits for you instead of being refused — `rta agent pending` lists it, `rta agent approve <id>` answers"
		if o.consentWait > 0 {
			how += "; it is refused anyway after " + durationFlag(o.consentWait)
		}
		out = append(out, view.Pair{Key: "consent", Value: how})
		switch {
		case o.consentNotify && notify.Available():
			out = append(out, view.Pair{Key: "notify", Value: "this desktop rings when a call is parked — `rta mcp ring` rings it now, to see that it shows"})
		case o.consentNotify:
			out = append(out, view.Pair{Key: "notify", Value: "no desktop notifier is installed here, so a parked call shows only in `rta agent pending`"})
		case notify.Available():
			out = append(out, view.Pair{Key: "notify", Value: "off — add --consent-notify to have this desktop ring when a call is parked"})
		}
	}
	if len(o.roots) > 0 {
		out = append(out, view.Pair{Key: "roots", Value: strings.Join(o.roots, ", ") +
			" — a path argument outside these is refused, and the directory the client starts in is not one unless it is listed"})
	}
	if len(o.areas) > 0 {
		out = append(out, view.Pair{Key: "areas", Value: strings.Join(o.areas, ", ") +
			" — only the tools of these are listed; a tool of any other area is absent, and a call naming one is an unknown tool"})
	}
	if o.maxResultSet {
		out = append(out, view.Pair{Key: "max result", Value: strconv.Itoa(o.maxResultMiB) + " MiB — a larger answer is withheld"})
	}
	return out
}

// mcpClients is every client rta registers with, or failing that, knows how to
// describe.
func mcpClients() []*aicli.Client {
	return slices.DeleteFunc(slices.Clone(aicli.Clients()), func(c *aicli.Client) bool { return c.MCP == nil })
}

func findClient(name string) (*aicli.Client, bool) {
	c, ok := aicli.Find(name)
	return c, ok && c.MCP != nil
}

// clientNames are the names of mcpClients, sorted.
func clientNames() []string {
	clients := mcpClients()
	names := make([]string, len(clients))
	for i, c := range clients {
		names[i] = c.Name
	}
	sort.Strings(names)
	return names
}

// clientCompletions offers them, each with what it is.
func clientCompletions() []cobra.Completion {
	clients := mcpClients()
	out := make([]cobra.Completion, len(clients))
	for i, c := range clients {
		out[i] = cobra.CompletionWithDesc(c.Name, c.Label)
	}
	return out
}

// clientFor is the client a person names, one rta has never heard of included, but for
// a name near one it knows: that is a typo, and the block it would be answered with is
// for a client nobody has.
func clientFor(name string) (*aicli.Client, *view.Error) {
	if c, ok := findClient(name); ok {
		return c, nil
	}
	if handover.IsValue(name) {
		return nil, serveUsage("a value stands where the name of a client goes", "have a new one issued, since this one has been on a command line")
	}
	names := clientNames()
	closest := plausibleSuggestions(name, names)
	if len(closest) == 0 {
		return otherClient(name), nil
	}
	for i, n := range closest {
		closest[i] = strconv.Quote(n)
	}
	return nil, &view.Error{Code: CodeUsage,
		Message: fmt.Sprintf("unknown client %q — the closest %s %s", name,
			format.Plural(len(closest), "match is", "matches are"), strings.Join(closest, ", ")),
		Hint: "rta registers with " + strings.Join(names, ", ") +
			"; any other name prints the standard block for that client to add"}
}

// missingClient is the refusal of a command line that names none.
func missingClient(cmd *cobra.Command) *view.Error {
	return &view.Error{Code: CodeUsage,
		Message: "missing <client> — usage: " + cmd.UseLine(),
		Hint:    "register with " + clientChoices(aicli.HostEnv()) + "; `rta init` offers each one found here"}
}

// otherClient is a client rta has never heard of, for the operator who typed
// its name anyway: Windsurf, Zed, Cline, Claude Desktop, JetBrains — anything
// that speaks MCP over stdio takes the standard mcpServers block. All rta can
// honestly say is the block and that it does not know where this one keeps
// it; it never runs anything for it.
func otherClient(name string) *aicli.Client {
	return &aicli.Client{Name: name, Label: name, MCP: &aicli.MCP{
		Key:   standardKey,
		AddTo: "wherever " + name + " keeps its MCP servers — rta does not know where",
		Note:  "this is the standard " + standardKey + " shape, which most clients read; " + otherShapes(),
	}}
}

// standardKey is what most clients keep their servers under, the shape Claude
// Desktop established.
const standardKey = "mcpServers"

// otherShapes names the clients whose file has another shape than the standard
// one, and what shows each: "VS Code keeps its servers under `servers` instead
// and Codex reads TOML (`rta mcp install vscode --show`, …)".
func otherShapes() string {
	others := slices.DeleteFunc(mcpClients(), func(c *aicli.Client) bool { return c.MCP.Key == standardKey })
	says, shows := make([]string, len(others)), make([]string, len(others))
	for i, c := range others {
		switch says[i] = c.Label + " keeps its servers under `" + c.MCP.Key + "` instead"; {
		case c.MCP.TOML:
			says[i] = c.Label + " reads TOML"
		case c.MCP.Form.Typed():
			says[i] += ", each in a form of its own"
		}
		shows[i] = "`rta mcp install " + c.Name + " --show`"
	}
	return format.And(says) + " (" + strings.Join(shows, ", ") + ")"
}

// clientChoices lists the clients a person can name, the ones found on this
// machine first and marked, since the one they have is the one they mean.
func clientChoices(env aicli.Env) string {
	var here, elsewhere []string
	for _, c := range mcpClients() {
		if c.Found(env) {
			here = append(here, c.Name+" (found here)")
		} else {
			elsewhere = append(elsewhere, c.Name)
		}
	}
	sort.Strings(here)
	sort.Strings(elsewhere)
	return strings.Join(append(here, elsewhere...), ", ")
}

func newMCPInstallCommand(reg *registry.Registry, opts *globalOpts) *cobra.Command {
	var (
		as            string
		show, global  bool
		consentWait   time.Duration
		maxResultMiB  int
		roots         []string
		areas         []string
		consentOn     bool
		noConsent     bool
		consentNotify bool
	)

	cmd := &cobra.Command{
		Use:   "install <client>",
		Short: "Register rta as an MCP server in a client (" + strings.Join(clientNames(), ", ") + ")",
		Long: "Registers rta with an MCP client, under a name, so that grants issued " +
			"while talking to one agent do not authorize every other client on this " +
			"machine.\n\n" +
			"Where a client ships its own command for editing its own configuration, " +
			"rta runs that. Where it does not, rta prints what to add and where, and " +
			"writes nothing: this is the file that gives an agent access to your " +
			"secrets, and it is worth reading before it changes. A client rta does not " +
			"list gets the standard block to add, and rta says it does not know where " +
			"that client keeps its configuration.\n\n" +
			"Run again, it compares what is registered with what you ask for: the same " +
			"says there is nothing to do, and a different name, path or option replaces " +
			"the old registration through the client's own commands.\n\n" +
			"The server's own options go into the registered line, because the client " +
			"is what launches the server: it asks you instead of refusing a call that " +
			"needs a grant unless --no-consent is given, and --consent-notify rings this " +
			"desktop when it does; --root widens the path gate, --max-result bounds an " +
			"answer, and --area (repeatable) lists only the tools of the areas it names " +
			"— the first word of a tool's name, kv for kv_get — which only narrows what " +
			"the agent is shown.",
		// ExactArgs alone. OnlyValidArgs refused a client it did not know in
		// cobra's words — `invalid argument "nope" for "rta mcp install"` — one
		// step ahead of the check in RunE that names every client rta does
		// know, which therefore never ran. ValidArgs stays for completion.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return missingClient(cmd)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		ValidArgs: clientCompletions(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, verr := clientFor(args[0])
			if verr != nil {
				return verr
			}

			if noConsent && cmd.Flags().Changed("consent") {
				return serveUsage("--consent and --no-consent say two different things",
					"drop one: a registration asks you by default, and --no-consent registers it to refuse")
			}
			serve := serveOptions{consent: consentOn && !noConsent, consentNotify: consentNotify}
			if cmd.Flags().Changed("consent-wait") {
				serve.consentWait = consentWait
			}
			if cmd.Flags().Changed("max-result") {
				serve.maxResultMiB, serve.maxResultSet = maxResultMiB, true
			}
			if verr := serve.validate(); verr != nil {
				return verr
			}
			if serve, verr = serve.withRoots(roots); verr != nil {
				return verr
			}
			if verr = emptyAreaFlag(cmd, areas); verr != nil {
				return verr
			}
			if serve, verr = serve.withAreas(reg, areas); verr != nil {
				return verr
			}

			name := strings.TrimSpace(as)
			if name == "" {
				name = client.Name
			}
			// The same rule `mcp serve --as` and `grant allow --agent` use,
			// and the same function: a name registered here that the grant
			// command would refuse is a server nobody can ever grant anything.
			if verr := grant.CheckAgent(name); verr != nil {
				return verr
			}

			outcome, err := installClient(cmd.Context(), cmd.ErrOrStderr(), installRequest{
				client: client, as: name, global: global, show: show, dryRun: opts.dryRun, serve: serve,
			})
			if err != nil {
				return err
			}
			if outcome.block {
				return renderClientBlock(cmd, opts, outcome.answer)
			}
			return renderView(cmd, opts, outcome.answer)
		},
	}
	cmd.Flags().StringVar(&as, "as", "",
		"name to register this agent under (default: the client's name)")
	cmd.Flags().BoolVar(&show, "show", false,
		"print what to add without running the client's own command")
	cmd.Flags().BoolVar(&global, "global", false,
		"install for every project instead of just this one, where the client supports it")
	cmd.Flags().BoolVar(&consentOn, "consent", true,
		"register the server to ask you instead of refusing when a call needs a grant")
	cmd.Flags().BoolVar(&noConsent, "no-consent", false,
		"register the server to refuse a call that needs a grant, instead of asking you")
	cmd.Flags().BoolVar(&consentNotify, "consent-notify", false,
		"with --consent, also ring this machine's desktop notification when a call is parked")
	cmd.Flags().Var(durationInto(&consentWait, consent.DefaultWait), "consent-wait",
		"with --consent, how long a parked call waits for your answer before it is refused, such as 90s or 5m")
	cmd.Flags().IntVar(&maxResultMiB, "max-result", plugin.DefaultResultLimit>>20,
		"the most a result may be, in MiB, before the server withholds it")
	cmd.Flags().StringSliceVar(&roots, "root", nil,
		"directory a caller may name in a path argument (repeatable); naming any replaces the default, "+
			"the directory the client starts the server in")
	cmd.Flags().StringSliceVar(&areas, "area", nil,
		"list only the tools of this area, the first word of a tool's name (repeatable; default: every area)")
	completeFlag(cmd, "root",
		func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveFilterDirs
		})
	completeFlag(cmd, "area", completeAreas(reg))
	return cmd
}

// installRequest is everything one registration is decided from, whether it is
// asked for by `rta mcp install` or by `rta init`.
type installRequest struct {
	client *aicli.Client
	as     string
	global bool
	show   bool
	dryRun bool
	serve  serveOptions
}

// installOutcome is what a registration came to: the pairs that say so, and
// whether they carry a block to add by hand rather than a registration made.
type installOutcome struct {
	answer view.KeyValue
	block  bool
}

// installStep is one command run through the client's own CLI.
type installStep struct {
	args   []string
	remove bool
	scope  aicli.Scope
}

// installClient registers rta with one client through its own command, or says
// what to add when it has none, is not installed, or was asked not to run.
//
// said receives the client's own words, both streams of them. Stdout is rta's
// answer, in the format -o asks for, and `claude mcp add` printing its own
// sentence into it put prose ahead of the json a script had asked for. A
// person at a terminal still reads both.
func installClient(ctx context.Context, said io.Writer, req installRequest) (installOutcome, error) {
	c := req.client
	self, err := paths.Executable()
	if err != nil {
		return installOutcome{}, view.Errorf("core.mcp.install.self", "locating the rta binary: %v", err).
			WithHint("the client is registered with this binary's path, so it has to be " +
				"one rta can name; `rta mcp install " + c.Name + " --show` prints the block to fill in")
	}
	server := aicli.Server{Command: self, Args: serveArgs(req.as, req.serve)}
	wd, _ := os.Getwd()
	block := func(why string) installOutcome {
		return installOutcome{answer: describeClient(c, server, req.as, req.global, req.serve, why), block: true}
	}

	if req.show || c.MCP.Add == nil {
		return block(""), nil
	}
	bin, found := onPath(c.Bin)
	if !found {
		return block(c.Bin + " is not on PATH, so rta ran nothing"), nil
	}
	home, _ := os.UserHomeDir()
	plan := planInstall(req, server, machine(home), wd)
	if plan.refuse != nil {
		return installOutcome{}, plan.refuse
	}
	receipt := installReceipt{client: c, req: req, wd: wd, plan: plan, line: plan.commandLine(bin)}

	if plan.nothingToDo() {
		receipt.verb = "already registered"
		return installOutcome{answer: receipt.answer()}, nil
	}
	if req.dryRun {
		receipt.verb = "would register"
		if plan.replaces() {
			receipt.verb = "would update"
		}
		return installOutcome{answer: receipt.answer()}, nil
	}

	run := &clientRun{ctx: ctx, c: c, bin: bin, name: ownName, code: "core.mcp.install", plan: plan, said: said,
		again: "`rta mcp install " + c.Name + "` makes one again"}
	switch why, err := run.all(); {
	case err != nil:
		return installOutcome{}, err
	case why != "":
		return block(why), nil
	}
	receipt.verb = "registered"
	if plan.replaces() {
		receipt.verb = "updated"
	}
	return installOutcome{answer: receipt.answer()}, nil
}

// clientRun is the steps of one registration being run through the client's own
// command, and what it takes to answer for the one that failed.
type clientRun struct {
	ctx context.Context
	c   *aicli.Client
	bin string
	// name is the server's, code what the codes of a refusal begin with, and again says
	// what makes a registration that is gone once more.
	name, code, again string

	plan  installPlan
	said  io.Writer
	done  int
	words bytes.Buffer
}

// all runs every step. why is set when the client did not do one and what to add by
// hand is the answer; an error is a registration that is not the one asked for.
func (r *clientRun) all() (why string, err error) {
	if r.plan.replaces() {
		defer shutdown.Hold()()
	}
	for _, step := range r.plan.steps {
		if err := r.do(step); err != nil {
			return r.failed(step, err)
		}
		r.done++
	}
	return "", nil
}

// do runs one step, keeping what the client said of it.
func (r *clientRun) do(step installStep) error {
	r.words.Reset()
	// One writer for both streams, the same value: exec copies them on a
	// single goroutine only then, and two writing into the same destination
	// at once is a race.
	return r.run(io.MultiWriter(r.said, &r.words), step.args)
}

// lastWords is how long each command of a replacement still has once rta was asked to
// stop: more than a client takes to start and write a file. A variable for the tests.
var lastWords = 10 * time.Second

// run runs the client's own command with args, both streams of it into said.
//
// **A replacement that has begun is finished, ^C or not.** Between its two halves the
// client has neither registration, and the old one may exist nowhere else. So its
// commands are in a process group of their own, where the ^C of the terminal does not
// reach them, and rta waits for each (shutdown.Hold), for as long as lastWords allows
// one that hangs.
func (r *clientRun) run(said io.Writer, args []string) error {
	ctx := r.ctx
	if r.plan.replaces() {
		longer, done := context.WithCancel(context.WithoutCancel(r.ctx))
		defer done()
		still := lastWords
		defer context.AfterFunc(r.ctx, func() { time.AfterFunc(still, done) })()
		ctx = longer
	}
	run := exec.CommandContext(ctx, r.bin, args...)
	if r.plan.replaces() {
		procgroup.Harden(run)
		run.Cancel = func() error {
			procgroup.Signal(run, syscall.SIGKILL)
			return nil
		}
	}
	run.WaitDelay = procgroup.WaitDelay
	run.Stdout, run.Stderr = said, said
	return run.Run()
}

// failed is what a registration answers when the client's own command refused
// a step. Not fatal for the ordinary case: a client whose command moved on is
// exactly when somebody needs the block instead, and failing there would leave
// them with nothing. What is fatal is a registration that is not the one asked
// for, which is an error and not a receipt, and the state a half-done
// replacement leaves, which is put back when it can be.
func (r *clientRun) failed(step installStep, err error) (why string, _ error) {
	manual := takeOut(r.c, r.name, step.scope)
	switch {
	case step.remove && r.done == 0 && r.ctx.Err() != nil:
		return "", view.Errorf(r.code+".remove",
			"%s was stopped as it took out the registration it holds: %v", r.c.Label, err).
			WithHint("run this again, whether it is out or not")
	case step.remove && r.done == 0:
		return "", view.Errorf(r.code+".remove",
			"%s would not take out the registration it holds: %v", r.c.Label, err).
			WithHint("nothing was changed; take it out yourself " + manual + ", then run this again")
	case step.remove:
		return "", view.Errorf(r.code+".remove",
			"%s is registered for every project, but %s would not take out the directory-only registration "+
				"that overrides it here: %v", r.name, r.c.Label, err).
			WithHint("take it out yourself " + manual)
	case r.plan.replaces() && r.done > 0:
		hint := "the registration it replaced is gone as well, and rta could not put it back; " + r.again
		if r.restore() {
			hint = "the registration it replaced is back as it was"
			// What rta does not hand to the client's command, the values of
			// credentials first, is not in the one that is back.
			if gone := r.plan.was.Drops(r.plan.was.Server); len(gone) > 0 {
				hint = "the registration it replaced is back, without " + format.And(gone)
			}
		}
		return "", view.Errorf(r.code+".add",
			"%s refused the new registration: %v", r.c.Label, err).WithHint(hint)
	case strings.Contains(strings.ToLower(r.words.String()), "already exists"):
		// A refusal because the name is taken is not a command that moved on, and
		// the block it was answered with is the one thing to add twice. It is not
		// success either: the registration the operator asked for is not the one
		// that is there, and rta could not read enough of the client's
		// configuration to compare the two.
		return "", view.Errorf(r.code+".exists",
			"%s already holds a registration for %s, and it is not the one asked for", r.c.Label, r.name).
			WithHint("take it out " + manual + ", then run this again")
	}
	fmt.Fprintf(r.said, "rta: %s could not register it (%v) — here is what to add instead\n", r.c.Bin, err)
	return fmt.Sprintf("%s could not register it (%v); what it said is above", r.c.Bin, err), nil
}

// restore puts back the registration a replacement took out and could not
// replace, through the same command that made it.
func (r *clientRun) restore() bool {
	return r.plan.restore != nil && r.run(r.said, r.plan.restore) == nil
}

// takeOut says how a person takes name out of a client by hand: with the exact line,
// or from the file where the client has none.
func takeOut(c *aicli.Client, name string, scope aicli.Scope) string {
	if c.MCP.Remove == nil {
		home, _ := os.UserHomeDir()
		return "of " + cmp.Or(plugin.ShortHome(audit.WrittenIn(c, machine(home)), home), c.MCP.AddToUser, c.MCP.AddTo) + " by hand"
	}
	return "with `" + c.Bin + " " + shellJoin(c.MCP.Remove(scope, name)) + "`"
}

// takeOutOf is takeOut for an entry rta has read, whose file it can name.
func takeOutOf(c *aicli.Client, name string, d *audit.Declared, home string) string {
	if c.MCP.Remove == nil {
		return "of " + plugin.ShortHome(d.File, home) + " by hand"
	}
	return takeOut(c, name, d.Scope)
}

// shadowed is the refusal to register name where the client goes by was, an entry of
// that name its own command does not write over: the new one would be there, and
// started by nobody.
func shadowed(code string, c *aicli.Client, name string, was *audit.Declared, home string) *view.Error {
	file := plugin.ShortHome(was.File, home)
	return view.Errorf(code, "%s goes by the server named %s in %s, and its own command writes in another file, which that one goes before",
		c.Label, name, file).
		WithHint("take it out of " + file + " by hand, then run this again; with --show, this prints what to write there instead")
}

// stillThere says that was, which the new entry goes before, is still in its file.
func stillThere(c *aicli.Client, was *audit.Declared, home string) string {
	return "the one of that name under `" + c.MCP.OlderKey + "` in " + plugin.ShortHome(was.File, home) + ", where an older " + c.Label +
		" kept them: " + c.Label + " goes by the new one, and its command does not take the old one out"
}

// ownName is the name rta registers itself under.
const ownName = "rta"

// scopeOf is the scope a registration goes to: every project's, but for a client with
// scopes that is not asked for that one.
func scopeOf(c *aicli.Client, global bool) aicli.Scope {
	if global || !c.MCP.ByScope {
		return aicli.ScopeUser
	}
	return aicli.ScopeLocal
}

// onPath finds a command the way the shell would. A command that is not there
// is an ordinary answer for a client the operator does not have, which is why
// this is not an error to carry.
func onPath(name string) (string, bool) {
	path, err := exec.LookPath(name)
	return path, err == nil
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = plugin.ShellWord(a)
	}
	return strings.Join(quoted, " ")
}

// installPlan is what a registration will run, decided from what is there.
type installPlan struct {
	steps []installStep
	// was is the entry in the target scope that the new one takes the place of, and
	// restore the command that puts it back, nil for one that nothing does.
	was     *audit.Declared
	restore []string
	// same is the entry there that is the one asked for already, and also what it has
	// beside that.
	same *audit.Declared
	also []string
	// redundant is a directory-only registration that --global makes
	// pointless, and worse than pointless: it overrides the new one here.
	redundant *audit.Declared
	// kept says why a directory-only registration that overrides the one --global
	// makes is left in place: it is not one rta made, or it sets something of the
	// operator's that nothing would bring back.
	kept string
	// changed says how a replaced registration differs.
	changed string
	// refuse is why the registration that is there cannot be replaced.
	refuse *view.Error
}

func (p installPlan) nothingToDo() bool { return len(p.steps) == 0 }

func (p installPlan) replaces() bool { return p.was != nil }

// isOff reports whether what is asked for is there, and the client does not start it.
func (p installPlan) isOff() bool { return p.same != nil && p.same.Off }

func turnOn(c *aicli.Client) string {
	return "turn it on in " + c.Label + ": it is registered as asked, and off there"
}

// commandLine is every command the plan runs, in order.
func (p installPlan) commandLine(bin string) string {
	lines := make([]string, len(p.steps))
	for i, s := range p.steps {
		lines[i] = bin + " " + shellJoin(s.args)
	}
	return strings.Join(lines, " && ")
}

// replacing is the plan that puts server in the place of was, an entry of the same
// name and scope.
//
// In one step with a client that puts it over the old one, which leaves nothing to put
// back when it fails. With the others the old one is taken out first: some refuse to
// add a name they hold.
func replacing(c *aicli.Client, name string, server aicli.Server, was *audit.Declared) installPlan {
	plan := installPlan{was: was}
	if c.MCP.Remove != nil && !c.MCP.Overwrites {
		plan.restore = was.PutBack(c, name)
		plan.steps = append(plan.steps, installStep{args: c.MCP.Remove(was.Scope, name), remove: true, scope: was.Scope})
	}
	plan.steps = append(plan.steps, installStep{args: c.MCP.Add(was.Scope, name, server), scope: was.Scope})
	return plan
}

// planInstall decides what to run for one client from what is registered.
//
// That is a comparison: the registration in the scope this install writes to is
// identical (nothing to run), different (taken out, then added again), or absent
// (added); and under --global a directory-only registration that would shadow the new
// one is taken out after it succeeds. A file rta cannot read may hold any of the
// three, and most clients would put the new one over what is there without a word.
//
// Only an entry `rta mcp install` made is replaced or taken out: under rta's name, and
// starting rta's server as it does. Another is the operator's to have given that name,
// one that starts rta in a container or over ssh included, and to put this one there
// would delete what rta did not write.
func planInstall(req installRequest, server aicli.Server, env aicli.Env, wd string) installPlan {
	c, target := req.client, scopeOf(req.client, req.global)
	var here, local *audit.Declared
	declared, unread := audit.DeclaredAs(c, env, wd, ownName)
	if len(unread) > 0 {
		return installPlan{refuse: cannotTell("core.mcp.install.unread", c, ownName, plugin.ShortHome(unread[0], env.Home))}
	}
	for _, d := range declared {
		switch {
		case d.Scope == target && here == nil:
			here = &d
		case d.Scope == aicli.ScopeLocal && target != aicli.ScopeLocal:
			local = &d
		}
	}
	plan := installPlan{}
	switch {
	case here == nil:
		plan.steps = []installStep{{args: c.MCP.Add(target, ownName, server), scope: target}}
	case here.Runs(server):
		plan.same, plan.also = here, here.Drops(server)
	case !audit.OwnServer(here.Server):
		plan.refuse = view.Errorf("core.mcp.install.exists",
			"%s holds a server named rta that `rta mcp install` did not register", c.Label).
			WithHint("take it out " + takeOutOf(c, ownName, here, env.Home) + ", or give it another name, then run this again")
	case here.Over:
		plan.refuse = shadowed("core.mcp.install.shadowed", c, ownName, here, env.Home)
	case len(here.Drops(server)) > 0:
		// Taking an entry out and adding it again makes a new entry from what rta
		// passes it: the variables the operator set on the old one do not come back,
		// and rta registers none of its own. One of them is usually where the server
		// keeps its data (XDG_DATA_HOME), and an entry that quietly starts
		// looking in another place is the "registered, and no traffic" report
		// again. So it is theirs to replace, with the variables in front of them.
		plan.refuse = view.Errorf("core.mcp.install.env",
			"the registration %s holds has %s, which replacing it would drop",
			c.Label, format.And(here.Drops(server))).
			WithHint("take it out " + takeOutOf(c, ownName, here, env.Home) + " and add it again with the " +
				"options you want and your own variables, or leave it as it is")
	default:
		plan = replacing(c, ownName, server, here)
		plan.changed = describeChange(here.Server, server, req.as)
	}
	switch {
	case !req.global || local == nil:
	case !audit.OwnServer(local.Server):
		plan.kept = "is not one rta made"
	case len(local.Drops(server)) > 0:
		// What the replacement above refuses for the same reason: a removal
		// is the client's own command, and it takes the variables with it.
		plan.kept = "has " + format.And(local.Drops(server)) + ", which removing it would drop"
	default:
		plan.redundant = local
		plan.steps = append(plan.steps, installStep{args: c.MCP.Remove(aicli.ScopeLocal, ownName), remove: true, scope: aicli.ScopeLocal})
	}
	return plan
}

// cannotTell is the refusal to register name with c where a file of c's own does not
// read.
func cannotTell(code string, c *aicli.Client, name, file string) *view.Error {
	return view.Errorf(code, "%s cannot be read, so rta cannot tell whether %s has a server named %s", file, c.Label, name).
		WithHint("`rta audit clients` says more of the file; with --show, this prints what to add to it by hand")
}

// describeChange says how a registration that is there differs from the one
// asked for, in the three things that can differ.
func describeChange(was, server aicli.Server, as string) string {
	var parts []string
	if old := audit.ServedAs(was.Args); old != as {
		if old == "" {
			old = "no name"
		}
		parts = append(parts, "name "+old+" → "+as)
	}
	if was.Command != server.Command {
		parts = append(parts, "binary "+was.Command+" → "+server.Command)
	}
	oldOpts, newOpts := optionTail(was.Args), optionTail(server.Args)
	if !slices.Equal(oldOpts, newOpts) {
		parts = append(parts, "options "+orNone(oldOpts)+" → "+orNone(newOpts))
	}
	if len(parts) == 0 {
		parts = append(parts, "arguments "+shellJoin(was.Args)+" → "+shellJoin(server.Args))
	}
	return strings.Join(parts, "; ")
}

// optionTail is what follows `mcp serve --as <name>` in a registered line.
func optionTail(args []string) []string {
	for i := 0; i+3 < len(args); i++ {
		if args[i] == "mcp" && args[i+1] == "serve" && args[i+2] == "--as" {
			return args[i+4:]
		}
	}
	return nil
}

func orNone(args []string) string {
	if len(args) == 0 {
		return "none"
	}
	return shellJoin(args)
}

// installReceipt is what a registration answers with, in every one of its
// verbs: registered, would register, updated, would update, already registered.
type installReceipt struct {
	client *aicli.Client
	req    installRequest
	wd     string
	plan   installPlan
	line   string
	verb   string
}

// answer is the receipt as pairs: which client, the agent name it was
// registered under, the command line that did it, which scope that put it in,
// and what an agent registered this way can reach.
//
// The command line is part of the answer because it is the one thing rta did
// to a file it does not own, and the only record of which scope a client's
// own flag put it in. The scope is a line of its own because the default of
// the client's command is the current directory, which is not where somebody
// who ran this from their downloads folder will ever start the client.
func (r installReceipt) answer() view.KeyValue {
	c := r.client
	pairs := []view.Pair{
		{Key: r.verb, Value: c.Label},
		{Key: "as", Value: r.req.as},
	}
	if r.line != "" {
		ran := "ran"
		if strings.HasPrefix(r.verb, "would") {
			ran = "would run"
		}
		pairs = append(pairs, view.Pair{Key: ran, Value: r.line})
	}
	pairs = append(pairs, view.Pair{Key: "scope", Value: scopeLine(c, r.req.global, r.wd)})
	if r.plan.replaces() {
		pairs = append(pairs, view.Pair{Key: "changed", Value: r.plan.changed})
		if r.plan.was.Older {
			home, _ := os.UserHomeDir()
			pairs = append(pairs, view.Pair{Key: "left there", Value: stillThere(c, r.plan.was, home)})
		}
	}
	if red := r.plan.redundant; red != nil {
		drop := "removed"
		if strings.HasPrefix(r.verb, "would") {
			drop = "would remove"
		}
		what := "the directory-only registration for " + r.wd
		if tail := optionTail(red.Server.Args); len(tail) > 0 && !slices.Equal(tail, optionTail(serveArgs(r.req.as, r.req.serve))) {
			what += " (started with " + orNone(tail) + ", which this one does not carry)"
		}
		pairs = append(pairs, view.Pair{Key: drop, Value: what + ", which would have overridden this one there"})
	}
	if r.plan.kept != "" {
		keep := "kept"
		if strings.HasPrefix(r.verb, "would") {
			keep = "would keep"
		}
		pairs = append(pairs, view.Pair{Key: keep, Value: "the directory-only registration for " + r.wd +
			" " + r.plan.kept + ", so it stays and overrides this one there — take it out " +
			takeOut(r.client, ownName, aicli.ScopeLocal)})
	}
	if len(r.plan.also) > 0 {
		pairs = append(pairs, view.Pair{Key: "also has", Value: format.And(r.plan.also)})
	}
	pairs = append(pairs, r.req.serve.pairs()...)
	next, reach := r.nextAndReach()
	return view.KeyValue{Pairs: append(pairs,
		view.Pair{Key: "next", Value: next},
		view.Pair{Key: "reach", Value: reach})}
}

// scopeLine says where a registration with c made in wd is.
func scopeLine(c *aicli.Client, global bool, wd string) string {
	switch {
	case c.MCP.Everywhere != "":
		return c.MCP.Everywhere
	case global:
		return "every project (" + c.Label + "'s user scope)"
	}
	return "this directory only (" + wd + ") — add --global for every project"
}

func (r installReceipt) nextAndReach() (next, reach string) {
	c, as := r.client, r.req.as
	switch {
	case strings.HasPrefix(r.verb, "would"):
		next = "run without --dry-run to register it"
	case r.plan.isOff():
		next = turnOn(c)
	case r.verb == "already registered":
		next = "nothing to do — it is registered exactly as asked; a " + c.Label +
			" session opened before it was needs a restart to see it"
	default:
		where := ""
		if c.MCP.ByScope && !r.req.global {
			where = " in this directory"
		}
		next = "restart " + c.Label + where + ", " + r.req.serve.smokeTest() + ", and `rta agent overview` shows it connected"
	}
	reach = "only the reads that aim nowhere it chooses until you say otherwise — " +
		"`rta grant allow <capability> --agent " + as + "` lets one more thing through, and it expires on its own"
	if r.req.serve.consent {
		reach = "a call that needs a grant waits for your answer — `rta agent pending` lists it; " +
			"`rta grant allow <capability> --agent " + as + "` grants ahead of time, and it expires on its own"
	}
	return next, reach
}

// renderClientBlock answers with describeClient's pairs, the block among them
// in every format but pretty, where it is printed after them as it is.
//
// The block is copied, not read. Each of its lines is a TOML key and its
// value or a JSON member, and the key/value renderer wraps a value to the
// terminal's width as the prose it takes it for: a path to the binary longer
// than the room beside the key put `command =` on one line and its quoted
// value on the next, and split a JSON string across two, so a narrow
// terminal handed somebody a block neither format parses. After the pairs it
// is drawn at its natural width, through the same renderer so it is cleaned
// of what a terminal would act on as every value is, and a line wider than
// the screen is the terminal's to fold on the screen and keep whole in a
// copy. -o json and the rest carry it as the value it is, which is where a
// script provisioning a machine lifts it from.
func renderClientBlock(cmd *cobra.Command, opts *globalOpts, answer view.KeyValue) error {
	format, err := opts.format()
	if err != nil {
		return err
	}
	if format != cli.Pretty {
		return renderView(cmd, opts, answer)
	}
	var block view.Text
	pairs := make([]view.Pair, 0, len(answer.Pairs))
	for _, p := range answer.Pairs {
		if p.Key == "block" {
			block = view.Text{Body: p.Value, Syntax: p.Syntax}
			continue
		}
		pairs = append(pairs, p)
	}
	out := cmd.OutOrStdout()
	o := renderOptions(cmd, format, opts.noColor)
	if err := cli.Render(out, view.KeyValue{Pairs: pairs}, o); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return err
	}
	o.Width = 0
	return cli.Render(out, block, o)
}

// describeClient is what to add and where, which is all rta does for a client
// that cannot configure itself — and what it answers for one that can, under
// --show, or when that client's own command is missing or failed. why says
// which of those it is, when it is a failure the operator did not ask for.
//
// The block is a value of its own rather than lines of prose around it, so a
// script provisioning a machine lifts it out of -o json whole, and a terminal
// lays its lines out as they were written rather than reflowing them as a
// sentence. "as" is the same pair the receipt carries, so whichever answer
// came back, the agent name is read from one place.
func describeClient(c *aicli.Client, server aicli.Server, as string, global bool, o serveOptions, why string) view.KeyValue {
	file := c.MCP.AddTo
	if global && c.MCP.AddToUser != "" {
		file = c.MCP.AddToUser
	}
	pairs := []view.Pair{{Key: "client", Value: c.Label}}
	if why != "" {
		pairs = append(pairs, view.Pair{Key: "why", Value: why})
	}
	pairs = append(pairs,
		view.Pair{Key: "add to", Value: file},
		view.Pair{Key: "block", Value: strings.TrimRight(c.MCP.Block(ownName, server), "\n"), Syntax: blockSyntax(c)},
		view.Pair{Key: "as", Value: as},
	)
	pairs = append(pairs, o.pairs()...)
	if c.MCP.Note != "" {
		pairs = append(pairs, view.Pair{Key: "note", Value: c.MCP.Note})
	}
	return view.KeyValue{Pairs: append(pairs,
		view.Pair{Key: "next",
			Value: "add the block to that file yourself — rta writes nothing there. The `--as " + as +
				"` in it names this agent: grants are issued to that name, so one issued for another " +
				"client does not reach it, and `rta lock add " + as + "` freezes it"},
		view.Pair{Key: "then",
			Value: "restart " + c.Label + ", " + o.smokeTest() + ", and `rta agent overview` shows it connected"})}
}

// blockSyntax is what a client's own file, and so the block for it, is written in.
func blockSyntax(c *aicli.Client) string {
	if c.MCP.TOML {
		return "toml"
	}
	return "json"
}
