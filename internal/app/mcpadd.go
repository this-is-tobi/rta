package app

import (
	"cmp"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta mcp add` registers an MCP server of anybody's with a client, with `rta kv exec`
// or `rta kv headers` in front of it: the client's file has the name of an entry of the
// store where it would have a token.
//
// The line it writes is one a person can write, and `rta audit clients --fix` prints
// it. What this adds is that it is right the first time: the path of rta, the variables
// that move its directories, the client's own command and its quoting, and an entry the
// server can read once nobody is at a terminal.
//
// **It exposes an entry only with somebody at a terminal**, asked what that means
// first, and never on the word of a flag. `rta kv expose` is among the commands the
// rules of an AI client stop, and a second way to it that answers a pipe would be the
// way round them.

// addFlags are the flags of `rta mcp add`, as typed.
type addFlags struct {
	secrets, env, headers []string
	url                   string
	global, show          bool
}

func newMCPAddCommand(opts *globalOpts) *cobra.Command {
	var f addFlags
	cmd := &cobra.Command{
		Use:   "add <client> <name> [flags] [-- <command>...]",
		Short: "Register an MCP server that reads its secrets from the store",
		Long: "Registers an MCP server, of anybody's, with an MCP client, and has rta hand it entries of the store as the " +
			"client starts it. The client's settings then have the name of an entry where they would have a token, and " +
			"changing the token is one `rta kv set`.\n\n" +
			"--secret KEY gives the server the entry in the variable its key names (api-token as API_TOKEN), and " +
			"--secret VARIABLE=KEY in the one the server reads. For a remote server, --url is its address and --header " +
			"a header with the entry in braces, with a client that asks a command for its headers.\n\n" +
			"A client has nobody to ask for a passphrase, so the entry has to be one programs can read (`rta kv expose`). " +
			"At a terminal this says so, asks, and does it.\n\n" +
			"As `rta mcp install`, it runs the client's own command where there is one and prints what to add where there " +
			"is none. A server registered under the name already is replaced; what would be lost with it is shown first, " +
			"and asked about.",
		Args: func(cmd *cobra.Command, args []string) error {
			names, _ := addLine(cmd, args)
			switch len(names) {
			case 0:
				return missingClient(cmd)
			case 1:
				return serveUsage("missing <name> — usage: "+cmd.UseLine(),
					"the name is what "+names[0]+" lists the server under, such as github")
			case 2:
				return nil
			}
			return serveUsage("more than a client and a name before the --",
				"the command that starts the server goes after it: `"+cmd.CommandPath()+" "+shellJoin(names[:2])+
					" --secret <key> -- <command>`")
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			// Not ArgsLenAtDash, which says nothing while a line is completed.
			switch {
			case slices.Contains(os.Args[:len(os.Args)-1], "--"):
				return nil, cobra.ShellCompDirectiveDefault
			case len(args) == 0:
				return clientCompletions(), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			names, line := addLine(cmd, args)
			client, verr := clientFor(names[0])
			if verr != nil {
				return verr
			}
			a, verr := newAddition(client, names[1], line, f)
			if verr != nil {
				return verr
			}
			outcome, err := a.register(cmd, opts)
			if err != nil {
				return err
			}
			if outcome.block {
				return renderClientBlock(cmd, opts, outcome.answer)
			}
			return renderView(cmd, opts, outcome.answer)
		},
	}
	// Not StringSlice: a key, a value and a header may each hold a comma.
	cmd.Flags().StringArrayVar(&f.secrets, "secret", nil,
		"entry of the store to hand the server, as KEY or VARIABLE=KEY (repeatable)")
	cmd.Flags().StringArrayVar(&f.env, "env", nil,
		"variable to start the server with that is no secret, as NAME=value (repeatable)")
	cmd.Flags().StringVar(&f.url, "url", "",
		"address of a remote server, in place of a command")
	cmd.Flags().StringArrayVar(&f.headers, "header", nil,
		"with --url, a header to call it with, an entry of the store in braces: 'Authorization: Bearer {KEY}' (repeatable)")
	cmd.Flags().BoolVar(&f.global, "global", false,
		"register for every project instead of just this one, where the client supports it")
	cmd.Flags().BoolVar(&f.show, "show", false,
		"print what to add without running the client's own command")
	completeFlag(cmd, "secret", func(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return keysNotGiven(cmd, f.secrets), cobra.ShellCompDirectiveNoFileComp
	})
	completeFlag(cmd, "env", cobra.NoFileCompletions)
	completeFlag(cmd, "url", cobra.NoFileCompletions)
	completeFlag(cmd, "header", cobra.NoFileCompletions)
	return cmd
}

// addLine splits the arguments at the -- into the client and the name, and the
// server's own command.
func addLine(cmd *cobra.Command, args []string) (names, line []string) {
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		return args[:dash], args[dash:]
	}
	return args, nil
}

// addition is one server to be registered with a client.
type addition struct {
	client *aicli.Client
	name   string
	server aicli.Server
	// line is the command of a server the client starts, as it was typed.
	line   []string
	handed []handed
	// typed are the variables --env gives.
	typed  []string
	global bool
	show   bool
	// warnings are what the audit would say of it, short of a reason not to.
	warnings []string
}

// handed is one entry of the store and where the server has it.
type handed struct {
	key string
	// in is a variable, or with header the name of a header.
	in     string
	header bool
}

func (h handed) String() string {
	if h.header {
		return "the header " + h.in + " from " + textclean.Record(h.key)
	}
	return h.in + " from " + textclean.Record(h.key)
}

func (a addition) keys() []string {
	var keys []string
	for _, h := range a.handed {
		if !slices.Contains(keys, h.key) {
			keys = append(keys, h.key)
		}
	}
	return keys
}

// given names the variables and the headers the line has something for, the ones rta
// hands over as it starts the server included, as audit.Declared.Drops takes them.
func (a addition) given() []string {
	names := slices.Clone(a.typed)
	for _, h := range a.handed {
		if h.header {
			names = append(names, "the header "+h.in)
		} else {
			names = append(names, h.in)
		}
	}
	return names
}

// serverName is a name every client takes: the narrowest rule any of them has, but for
// what one adds to it (aicli.MCP.NameWithout).
var serverName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func newAddition(c *aicli.Client, name string, line []string, f addFlags) (addition, *view.Error) {
	a := addition{client: c, name: name, line: line, global: f.global, show: f.show}
	switch {
	case handover.IsValue(name):
		return a, serveUsage("a value stands where the name of the server goes",
			"the name is what "+c.Label+" lists the server under. Have a new value issued, since this one has been on a command line")
	case !serverName.MatchString(name):
		return a, serveUsage(textclean.Record(name)+" is no name for a server",
			"letters, digits, - and _, as in github or my-server: every client takes those")
	case strings.ContainsAny(name, c.MCP.NameWithout):
		return a, serveUsage(name+" is no name for a server of "+c.Label+"'s",
			"it takes none with "+strings.Join(strings.Split(c.MCP.NameWithout, ""), " or ")+" in it")
	case name == ownName:
		return a, serveUsage("rta is the name rta registers itself under",
			"`rta mcp install "+c.Name+"` does that; give this server another")
	}
	var verr *view.Error
	if f.url != "" || len(f.headers) > 0 {
		verr = a.remote(f)
	} else {
		verr = a.local(f)
	}
	if verr != nil {
		return a, verr
	}
	return a, a.grade()
}

// local is the server of a command the client starts.
func (a *addition) local(f addFlags) *view.Error {
	switch {
	case len(a.line) == 0:
		return serveUsage("missing the server: a command after --, or --url",
			"as in `rta mcp add "+a.client.Name+" "+a.name+" --secret <key> -- npx -y <package>@<version>`")
	case len(f.secrets) == 0:
		hint := "name an entry with --secret, as `rta kv list` lists them"
		if a.client.MCP.Add != nil {
			hint += "; a server that needs none is registered with " + a.client.Label + "'s own command"
		}
		return serveUsage("no entry of the store is named, so there is nothing for rta to hand the server", hint)
	}
	args := []string{"kv", "exec"}
	taken := map[string]bool{}
	twice := func(variable string) *view.Error {
		return serveUsage(variable+" is given twice", "name the variable of one, as in `--secret OTHER_NAME=<key>`")
	}
	for _, word := range f.secrets {
		e, verr := secretNamed(word)
		if verr != nil {
			return verr
		}
		word, variable := e.Variable+"="+e.Key, e.Variable
		if variable == "" {
			word, variable = kv.ExecWord(e.Key), kv.VariableOf(e.Key)
		}
		if taken[variable] {
			return twice(variable)
		}
		taken[variable] = true
		args = append(args, word)
		a.handed = append(a.handed, handed{key: e.Key, in: variable})
	}
	var env []string
	for _, line := range f.env {
		variable, _, ok := strings.Cut(line, "=")
		switch {
		case !ok || !handover.IsVariable(variable) || handover.IsValue(variable):
			// Not repeated: it may be a value with its name left out.
			return serveUsage("--env takes NAME=value, and one is not",
				"a name is letters, digits and _, and does not start with a digit").WithInput("env")
		case taken[variable]:
			return twice(variable)
		}
		taken[variable] = true
		a.typed = append(a.typed, variable)
		env = append(env, line)
	}
	for _, line := range paths.Moved() {
		// rta's own, for it to find this store from the client. One that is given is
		// somebody's who knows better.
		if variable, _, _ := strings.Cut(line, "="); !taken[variable] {
			env = append(env, line)
		}
	}
	command, verr := a.command()
	if verr != nil {
		return verr
	}
	self, verr := a.self()
	if verr != nil {
		return verr
	}
	a.server = aicli.Server{Command: self, Env: env,
		Args: slices.Concat(args, []string{"--", command}, a.line[1:])}
	return nil
}

// secretNamed reads one --secret. A value written there is refused without being
// repeated: `--secret API_TOKEN=ghp_…` is what somebody writes who takes it for an
// assignment.
func secretNamed(word string) (handover.Entry, *view.Error) {
	e, ok := handover.ParseEntry(word)
	switch {
	case handover.IsValue(word):
		return e, kv.ValueForName()
	case !ok:
		return e, serveUsage("--secret takes KEY or VARIABLE=KEY, and one is neither",
			"a variable is letters, digits and _, and does not start with a digit").WithInput("secret")
	}
	return e, nil
}

// command is the server's own command for the file: a name as it was typed, and a
// path from anywhere, since the client starts it from wherever it was started itself.
func (a addition) command() (string, *view.Error) {
	name := a.line[0]
	if !a.show {
		if _, verr := lookUp(name); verr != nil {
			verr.Code = "core.mcp.add.command"
			return "", verr
		}
	}
	if !strings.Contains(name, "/") {
		return name, nil
	}
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", view.Errorf("core.mcp.add.command", "%s: %v", textclean.Record(name), err)
	}
	return abs, nil
}

func (a addition) self() (string, *view.Error) {
	self, err := paths.Executable()
	if err != nil {
		return "", view.Errorf("core.mcp.add.self", "locating the rta binary: %v", err).
			WithHint("the client is registered with this binary's path, so it has to be one rta can name")
	}
	return self, nil
}

// remote is the server of an address the client calls.
func (a *addition) remote(f addFlags) *view.Error {
	c := a.client
	switch {
	case f.url == "":
		return serveUsage("--header is for a remote server, and --url gives none",
			"a server the client starts takes its secrets in variables: --secret VARIABLE=KEY")
	case len(a.line) > 0:
		return serveUsage("--url is a server that runs already, and a command after -- starts one", "give one or the other")
	case len(f.secrets) > 0 || len(f.env) > 0:
		return serveUsage("a remote server has no environment to put --secret or --env in",
			"an entry goes in a header: --header 'Authorization: Bearer {KEY}'")
	case len(f.headers) == 0:
		return serveUsage("no --header, so there is nothing of the store to call the server with",
			"an entry goes in braces: --header 'Authorization: Bearer {KEY}'")
	}
	if u, err := url.Parse(f.url); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return serveUsage("--url takes the http or https address of a server", "as in https://mcp.example.com/mcp").WithInput("url")
	}
	templates, verr := headerTemplates(f.headers)
	if verr != nil {
		verr.Hint = "a header is written as curl takes it, with an entry of the store in braces: --header 'Authorization: Bearer {KEY}'"
		return verr
	}
	words := make([]string, len(templates))
	for i, h := range templates {
		words[i] = plugin.ShellWord(h.name + ": " + h.value)
		for _, m := range handover.InHeader.FindAllStringSubmatch(h.value, -1) {
			if handover.IsValue(m[1]) {
				return kv.ValueForName()
			}
			a.handed = append(a.handed, handed{key: m[1], in: h.name, header: true})
		}
	}
	if c.MCP.HeadersHelper == "" {
		return a.named(f.url, templates)
	}
	self, verr := a.self()
	if verr != nil {
		return verr
	}
	a.server = aicli.Server{URL: f.url, Headers: audit.HeadersLine(self, words)}
	return nil
}

// named is the server of an address with a client that asks no command for its headers
// and whose own command takes one that names a variable: the entry is in the client's
// environment, where rta puts it, and its name in the file.
func (a *addition) named(address string, templates []header) *view.Error {
	c := a.client
	refuse := view.Errorf("core.mcp.add.header",
		"%s asks no command for the headers of a remote server, so rta has no place to hand it one", c.Label).
		WithHint(a.fromItsOwnEnvironment())
	if len(c.MCP.Refs) == 0 || c.MCP.Add == nil {
		return refuse
	}
	holds := map[string]string{}
	for _, key := range a.keys() {
		variable := kv.VariableOf(key)
		if other, taken := holds[variable]; taken {
			return serveUsage(textclean.Record(other)+" and "+textclean.Record(key)+" are both "+variable+" to a program, and it has one of a name",
				"`rta kv rename` gives one of them another name")
		}
		holds[variable] = key
	}
	server := aicli.Server{URL: address}
	for _, h := range templates {
		value := handover.InHeader.ReplaceAllStringFunc(h.value, func(at string) string {
			return c.MCP.Refs[0].Spell(kv.VariableOf(strings.Trim(at, "{}")))
		})
		server.Sent = append(server.Sent, h.name+": "+value)
	}
	if c.MCP.Add(scopeOf(c, a.global), a.name, server) == nil {
		return refuse
	}
	a.server = server
	return nil
}

// throughItself reports whether the server has its entries from the client, which has to
// be started with them, and not from an rta that the client starts.
func (a addition) throughItself() bool { return len(a.server.Sent) > 0 }

// launch is the line that starts the client with the entries in its environment.
func (a addition) launch() string {
	words := make([]string, len(a.keys()))
	for i, key := range a.keys() {
		words[i] = plugin.ShellWord(kv.ExecWord(key))
	}
	return "`rta kv exec " + strings.Join(words, " ") + " -- " + a.client.Launch() + "`"
}

// fromItsOwnEnvironment is the way left for a header with a client that reads one from
// its environment and nowhere else: started by rta, it has the entry there.
func (a addition) fromItsOwnEnvironment() string {
	c := a.client
	if len(c.MCP.Refs) == 0 || c.Bin == "" {
		return "a server that runs on this machine takes its secrets in variables: --secret VARIABLE=KEY, and its command after --"
	}
	refs := a.keys()
	for i, key := range refs {
		refs[i] = c.MCP.Refs[0].Spell(kv.VariableOf(key))
	}
	return "it reads one from its own environment: start it with " + a.launch() +
		", and write " + format.And(refs) + " in the " + format.Plural(len(refs), "header", "headers") + ", in " + c.MCP.AddTo
}

// grade refuses a server `rta audit clients` would fail once it is registered, and
// keeps what it would only warn of.
func (a *addition) grade() *view.Error {
	for _, f := range audit.Unsafe(a.client, a.name, a.server) {
		if f.Status != findings.Fail {
			a.warnings = append(a.warnings, f.Detail)
			continue
		}
		hint := "keep the value in the store: `rta kv set <key> --expose` asks for it, and --secret VARIABLE=KEY hands it to the " +
			"server. Have a new one issued, since this one has been on a command line"
		if a.server.URL != "" {
			hint = "keep the value in the store, and name it in braces: --header 'Authorization: Bearer {KEY}'. " +
				"Have a new one issued, since this one has been on a command line"
			if strings.HasPrefix(strings.ToLower(a.server.URL), "http:") {
				hint = "give its https address: over http, whoever is on the way reads the header"
			}
		}
		return view.Errorf("core.mcp.add.unsafe", "%s would be %s", a.name, f.Detail).WithHint(hint)
	}
	return nil
}

// register has the client's own command register the server, or says what to add.
func (a addition) register(cmd *cobra.Command, opts *globalOpts) (installOutcome, error) {
	c := a.client
	wd, _ := os.Getwd()
	r := addReceipt{addition: a, wd: wd}
	var verr *view.Error
	if !a.throughItself() {
		// Otherwise it is a person at a terminal who starts the client with them.
		r.lacking, verr = kv.NotExposed(a.keys())
		r.problem = verr
	}
	if a.show || c.MCP.Add == nil {
		return r.block(""), nil
	}
	bin, found := onPath(c.Bin)
	if !found {
		return r.block(c.Bin + " is not on PATH, so rta ran nothing"), nil
	}
	if c.MCP.Add(scopeOf(c, a.global), a.name, a.server) == nil {
		return r.block(c.Label + "'s own command has no place for all of this, so rta ran nothing"), nil
	}
	if verr != nil {
		return installOutcome{}, verr
	}
	if verr = r.planned(); verr != nil {
		return installOutcome{}, verr
	}
	r.line = r.plan.commandLine(bin)
	r.verb = "would register"
	switch {
	case r.plan.nothingToDo():
		r.verb = "already registered"
	case r.plan.replaces():
		r.verb = "would update"
	}
	if opts.dryRun {
		return installOutcome{answer: r.answer()}, nil
	}
	if err := r.agreed(cmd, opts); err != nil {
		return installOutcome{}, err
	}
	if len(r.lacking) > 0 {
		if verr := kv.Expose(cmd.Context(), r.lacking); verr != nil {
			return installOutcome{}, verr
		}
		r.exposed, r.lacking = r.lacking, nil
	}
	run := &clientRun{ctx: cmd.Context(), c: c, bin: bin, name: a.name, code: "core.mcp.add", plan: r.plan, said: cmd.ErrOrStderr()}
	if r.plan.was != nil {
		run.again = itWas(a.name, r.plan.was)
	}
	why, err := run.all()
	switch {
	case err != nil:
		return installOutcome{}, r.stillExposed(err)
	case why != "":
		return r.block(why), nil
	case r.plan.replaces():
		r.verb = "updated"
	case !r.plan.nothingToDo():
		r.verb = "registered"
	}
	return installOutcome{answer: r.answer()}, nil
}

// planned decides what to run from what the client has under the name.
func (r *addReceipt) planned() *view.Error {
	c, target := r.client, scopeOf(r.client, r.global)
	home, _ := os.UserHomeDir()
	declared, unread := audit.DeclaredAs(c, machine(home), r.wd, r.name)
	if len(unread) > 0 {
		return cannotTell("core.mcp.add.unread", c, r.name, plugin.ShortHome(unread[0], home))
	}
	at := slices.IndexFunc(declared, func(d audit.Declared) bool { return d.Scope == target })
	if at != 0 && len(declared) > 0 && target == aicli.ScopeUser {
		r.overriddenBy(declared[0], home)
	}
	switch {
	case at < 0:
		r.plan.steps = []installStep{{args: c.MCP.Add(target, r.name, r.server), scope: target}}
	case !declared[at].Runs(r.server) || looksElsewhere(declared[at], r.server):
		was := &declared[at]
		if was.Over {
			return shadowed("core.mcp.add.shadowed", c, r.name, was, home)
		}
		r.plan = replacing(c, r.name, r.server, was)
		if was.Older {
			r.left = stillThere(c, was, home)
		} else {
			r.losing(was)
		}
	default:
		r.plan.same, r.plan.also = &declared[at], declared[at].Drops(r.server, r.given()...)
	}
	return nil
}

// looksElsewhere reports whether d has rta look for its files where s does not: the
// entry s names is then one of another store, or of none.
func looksElsewhere(d audit.Declared, s aicli.Server) bool {
	return slices.ContainsFunc(d.Server.Env, func(line string) bool {
		name, _, _ := strings.Cut(line, "=")
		return !slices.Contains(s.Env, line) &&
			(name == "HOME" || strings.HasPrefix(name, "RTA_") || strings.HasPrefix(name, "XDG_"))
	})
}

// itWas is what somebody makes the entry d again from, once it is gone.
func itWas(name string, d *audit.Declared) string {
	was := "it was `" + audit.Starts(name, d.Server) + "`"
	with := slices.Clone(d.Server.Env)
	if with = append(with, d.Drops(aicli.Server{Env: d.Server.Env})...); len(with) > 0 {
		was += ", with " + format.And(with)
	}
	return was
}

// overriddenBy says that nearer, an entry of the name in a scope before the one
// registered in, is the one the client goes by here.
func (r *addReceipt) overriddenBy(nearer audit.Declared, home string) {
	r.overridden = "in this directory, by the server of that name in " + plugin.ShortHome(nearer.File, home)
	if nearer.Scope == aicli.ScopeLocal {
		r.overridden = "in this directory, by the one registered for it alone — take that out " + takeOut(r.client, r.name, nearer.Scope)
	}
}

// losing is what goes with was. A credential the file has goes also where the new one
// sets the same variable, from the store: that one may be another, and the file the
// only place that has it.
func (r *addReceipt) losing(was *audit.Declared) {
	given := r.given()
	var values, keep []string
	keeps := func(with string) {
		if !slices.Contains(keep, with) {
			keep = append(keep, with)
		}
	}
	for _, name := range was.Drops(r.server, given...) {
		if slices.Contains(given, name) {
			values = append(values, "the value it has for "+name)
			continue
		}
		r.lost = append(r.lost, name)
		switch {
		case slices.ContainsFunc(was.Server.Env, func(line string) bool { return strings.HasPrefix(line, name+"=") }):
			keeps("--env NAME=value keeps a variable")
		case slices.Contains(was.Entries, name):
			keeps("--secret NAME=KEY keeps an entry")
		case r.server.URL != "" && strings.HasPrefix(name, "the header "):
			keeps("--header 'NAME: value' keeps a header")
		}
	}
	r.lost = append(r.lost, values...)
	if len(keep) > 0 {
		r.keep = " — " + format.And(keep)
	}
}

// addReceipt is what `rta mcp add` answers with, before it has done anything as after.
type addReceipt struct {
	addition
	wd   string
	plan installPlan
	line string
	verb string
	// lost names what goes with the entry that is replaced, keep says how some of it
	// need not, left that the entry itself stays, and overridden what the client goes by
	// here in place of this one.
	lost                   []string
	keep, left, overridden string
	// lacking are the entries no program can read yet, exposed the ones this made
	// readable, and problem is what keeps a program from reading any.
	lacking, exposed []string
	problem          *view.Error
}

// agreed asks what has to be asked before anything is changed: whether an entry may be
// read by any program from now on, and whether what is registered may go.
//
// One answer for both, with all of it in front of the person. Without a person, --yes
// answers for the second and for the first nothing does.
func (r addReceipt) agreed(cmd *cobra.Command, opts *globalOpts) error {
	replaces := r.plan.replaces() && (len(r.lost) > 0 || !audit.SameServer(r.plan.was.Server, r.server))
	if len(r.lacking) == 0 && !replaces {
		return nil
	}
	person := confirmTerminal()
	switch {
	case !person && len(r.lacking) > 0:
		return view.Errorf("core.mcp.add.notexposed", "%s %s not exposed, and %s has nobody to ask for what opens the store",
			format.And(recorded(r.lacking)), format.Plural(len(r.lacking), "is", "are"), r.client.Label).
			WithHint(r.exposeFirst() + "; then run this again")
	case opts.yes:
		return nil
	case !person:
		return &view.Error{Code: CodeConfirmRequired,
			Message: r.client.Label + " has a server named " + r.name + ", and replacing it needs confirmation",
			Hint:    "re-run with --yes to confirm, or --dry-run to preview"}
	}
	w := cmd.ErrOrStderr()
	if err := cli.Render(w, r.answer(), renderOptions(cmd, cli.Pretty, opts.noColor)); err != nil {
		return err
	}
	if !askToProceed(cmd.Context(), w) {
		return declinedConfirmation(w)
	}
	return nil
}

// stillExposed is err with what was exposed for a server that is not there.
func (r addReceipt) stillExposed(err error) error {
	var verr *view.Error
	if len(r.exposed) == 0 || !errors.As(err, &verr) {
		return err
	}
	said := *verr
	said.Hint = strings.TrimPrefix(said.Hint+"; ", "; ") + format.And(recorded(r.exposed)) + " " +
		format.Plural(len(r.exposed), "is", "are") + " exposed now: " + unexposing(r.exposed)
	return &said
}

func recorded(keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = textclean.Record(k)
	}
	return out
}

func unexposing(keys []string) string {
	return "`" + plugin.SurfaceCLI.Call("kv.unexpose", plugin.Arg{Name: "key", Value: keys, Positional: true}) + "` locks " +
		format.Plural(len(keys), "it", "them") + " again"
}

func (r addReceipt) exposeFirst() string {
	return "`" + plugin.SurfaceCLI.Call("kv.expose", plugin.Arg{Name: "key", Value: r.lacking, Positional: true}) +
		"` at a terminal lets programs read " + format.Plural(len(r.lacking), "it", "them") +
		" — or `rta kv set <key> --expose` for one the store does not have"
}

// answer is the receipt as pairs. Its words follow the verb: the same page is the
// preview a person is asked about and the record of what was done.
func (r addReceipt) answer() view.KeyValue {
	c := r.client
	would := strings.HasPrefix(r.verb, "would")
	pick := func(before, after string) string {
		if would {
			return before
		}
		return after
	}
	pairs := append([]view.Pair{{Key: r.verb, Value: c.Label}}, r.described()...)
	if r.line != "" {
		pairs = append(pairs, view.Pair{Key: pick("would run", "ran"), Value: r.line})
	}
	pairs = append(pairs, view.Pair{Key: "scope", Value: scopeLine(c, r.global, r.wd)})
	if was := r.plan.was; was != nil {
		pairs = append(pairs, view.Pair{Key: pick("would replace", "replaced"), Value: audit.Starts(r.name, was.Server)})
		if len(r.lost) > 0 {
			pairs = append(pairs, view.Pair{Key: pick("would lose", "lost"), Value: format.And(r.lost) + pick(r.keep, "")})
		}
		if r.left != "" {
			pairs = append(pairs, view.Pair{Key: "left there", Value: r.left})
		}
	}
	if len(r.plan.also) > 0 {
		pairs = append(pairs, view.Pair{Key: "also has", Value: format.And(r.plan.also)})
	}
	if r.overridden != "" {
		pairs = append(pairs, view.Pair{Key: "overridden", Value: r.overridden})
	}
	switch {
	case len(r.exposed) > 0:
		pairs = append(pairs, view.Pair{Key: "exposed", Value: readable(r.exposed, "now")})
	case len(r.lacking) > 0 && confirmTerminal():
		pairs = append(pairs, view.Pair{Key: "would expose", Value: readable(r.lacking, "then")})
	case len(r.lacking) > 0:
		pairs = append(pairs, view.Pair{Key: "first", Value: r.exposeFirst()})
	}
	pairs = append(pairs, r.warned()...)
	if would {
		return view.KeyValue{Pairs: pairs}
	}
	where := ""
	if c.MCP.ByScope && !r.global {
		where = " in this directory"
	}
	lock := unexposing(r.keys())
	if !slices.Equal(r.exposed, r.keys()) {
		// One that was exposed before may be so for something else.
		lock += ", unless something else reads " + format.Plural(len(r.keys()), "it", "one of them")
	}
	next := "restart " + c.Label + where + " — `rta doctor` says when a server waits for an entry it cannot read"
	if r.throughItself() {
		lock, next = "`"+c.Launch()+"` has "+c.Label+" forget the entry", r.handIt()
	}
	if r.plan.isOff() {
		next = turnOn(c)
	}
	return view.KeyValue{Pairs: append(pairs,
		view.Pair{Key: "undo", Value: "take it out " + takeOut(c, r.name, scopeOf(c, r.global)) + "; " + lock},
		view.Pair{Key: "next", Value: next})}
}

// handIt is how the client comes to have the entries that the server's headers name.
func (r addReceipt) handIt() string {
	return r.launch() + ", now and whenever it starts again, has the header filled in. " + r.client.MCP.Environment
}

// readable says what exposing keys means, since is when it begins: now, or then.
func readable(keys []string, since string) string {
	return format.And(recorded(keys)) + " — any program running as you can read " +
		format.Plural(len(keys), "it", "them") + " with no passphrase from " + since + " on"
}

// described is the server itself: what it is, and what rta hands it.
func (r addReceipt) described() []view.Pair {
	what, starts := "starts", audit.Starts(r.name, r.server)
	if r.server.URL != "" {
		what = "calls"
	}
	from := make([]string, len(r.handed))
	for i, h := range r.handed {
		from[i] = h.String()
	}
	pairs := []view.Pair{{Key: "server", Value: r.name}, {Key: what, Value: starts}, {Key: "with", Value: format.And(from)}}
	if len(r.server.Env) > 0 {
		pairs = append(pairs, view.Pair{Key: "env", Value: strings.Join(r.server.Env, ", ")})
	}
	return pairs
}

func (r addReceipt) warned() []view.Pair {
	pairs := make([]view.Pair, len(r.warnings))
	for i, w := range r.warnings {
		pairs[i] = view.Pair{Key: "warning", Value: w}
	}
	return pairs
}

// block is the answer for a client that is not to be, or cannot be, told by rta: what
// to add and where, and what has to be so for the server to start.
func (r addReceipt) block(why string) installOutcome {
	c := r.client
	pairs := []view.Pair{{Key: "client", Value: c.Label}}
	if why != "" {
		pairs = append(pairs, view.Pair{Key: "why", Value: why})
	}
	file := c.MCP.AddTo
	if r.global {
		file = cmp.Or(c.MCP.AddToUser, file)
	}
	pairs = append(pairs, r.described()...)
	switch {
	case r.problem != nil:
		pairs = append(pairs, view.Pair{Key: "first", Value: r.problem.Message + " — " + r.problem.Hint})
	case len(r.lacking) > 0:
		pairs = append(pairs, view.Pair{Key: "first", Value: r.exposeFirst()})
	case len(r.exposed) > 0:
		pairs = append(pairs, view.Pair{Key: "exposed", Value: readable(r.exposed, "now")})
	}
	pairs = append(pairs,
		view.Pair{Key: "add to", Value: file},
		view.Pair{Key: "block", Value: strings.TrimRight(c.MCP.Block(r.name, r.server), "\n")})
	pairs = append(pairs, r.warned()...)
	if c.MCP.Note != "" {
		pairs = append(pairs, view.Pair{Key: "note", Value: c.MCP.Note})
	}
	next := "add the block to that file yourself — rta writes nothing there — and restart " + c.Label
	if r.throughItself() {
		next = "add the block to that file yourself — rta writes nothing there. Then " + r.handIt()
	}
	return installOutcome{block: true, answer: view.KeyValue{Pairs: append(pairs, view.Pair{Key: "next", Value: next})}}
}
