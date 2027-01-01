package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/inputgroup"
	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/tui"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newExplainCommand implements `rta explain [capability]`: the capability
// card. Works for humans, works pasted into a prompt, and
// is what the MCP resources will serve.
func newExplainCommand(reg *registry.Registry, opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:         "explain [capability]",
		Annotations: readOnly(),
		Short:       "Describe capabilities: inputs, safety class, invocation forms",
		Long: "Without arguments, lists every registered capability.\n" +
			"With a capability ID (e.g. sys.cpu), prints its full card:\n" +
			"summary, safety class, inputs, and CLI/MCP invocation forms.\n" +
			"With a plugin (sys) or the start of an ID (net.hosts), lists the\n" +
			"capabilities under it. The words of the command do as well: sys cpu.",
		Args: func(cmd *cobra.Command, args []string) error {
			if spelled(args) {
				return nil
			}
			return cobra.MaximumNArgs(1)(cmd, args)
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nextWords(reg, args), cobra.ShellCompDirectiveNoFileComp
			}
			caps := reg.Capabilities()
			ids := make([]cobra.Completion, 0, len(caps))
			for _, c := range caps {
				ids = append(ids, cobra.CompletionWithDesc(c.ID, c.Summary))
			}
			return ids, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := opts.format()
			if err != nil {
				return err
			}
			renderOpts := renderOptions(cmd, format, opts.noColor)
			if len(args) == 0 {
				return cli.Render(cmd.OutOrStdout(), listingView(reg.Capabilities(), reg.Refused()), renderOpts)
			}
			id := strings.Join(args, ".")
			c, ok := reg.Capability(id)
			if !ok {
				// A plugin, or the start of an ID, is a question with an answer
				// in this command: what is under it. It was "unknown
				// capability" over three suggestions out of however many there
				// were, in no order a reader could use.
				//
				// Not for the ID of a capability rta refuses, whatever is under it:
				// the question was about that one, and the refusal is its answer.
				if _, waits := reg.RefusedCapability(id); !waits {
					if under, refused := capabilitiesUnder(reg, id); len(under)+len(refused) > 0 {
						return cli.Render(cmd.OutOrStdout(), listingView(under, refused), renderOpts)
					}
				}
				ve := capabilityNotFound(reg, id)
				if _, waits := reg.RefusedCapability(id); !waits {
					if hint := commandHint(cmd.Root(), id); hint != "" {
						ve = ve.WithHint(hint)
					}
				}
				_ = drawError(cmd.ErrOrStderr(), ve, renderOpts)
				// Marked, because it has just been printed. Returning it bare
				// made `rta explain <typo>` print the same error twice, in two
				// slightly different layouts — this one, then main's.
				return Rendered(ve)
			}
			return cli.Render(cmd.OutOrStdout(), cardView(reg, c), renderOpts)
		},
	}
}

// spelled reports whether args are the words of a command, `kv get` for kv.get.
// A first word with a dot in it is an ID already, and what follows one is an
// argument too many.
func spelled(args []string) bool {
	return len(args) > 1 && !strings.Contains(args[0], ".")
}

// nextWords is the words that can follow args in a command, each with its
// summary where it ends one.
func nextWords(reg *registry.Registry, args []string) []cobra.Completion {
	if strings.Contains(args[0], ".") {
		return nil
	}
	prefix := strings.Join(args, ".")
	var words []cobra.Completion
	seen := map[string]bool{}
	under, _ := capabilitiesUnder(reg, prefix)
	for _, c := range under {
		word, more, _ := strings.Cut(strings.TrimPrefix(c.ID, prefix+"."), ".")
		if seen[word] {
			continue
		}
		seen[word] = true
		if more == "" {
			word = cobra.CompletionWithDesc(word, c.Summary)
		}
		words = append(words, word)
	}
	return words
}

// capabilitiesUnder is the capabilities whose ID is prefix or begins with it
// and a dot — a plugin's name, or the start of a nested one (`net.hosts`) — in
// the registry's order, and the ones of them rta refuses to run. A trailing dot
// is the same prefix.
func capabilitiesUnder(reg *registry.Registry, prefix string) ([]plugin.Capability, []registry.Refused) {
	prefix = strings.TrimSuffix(prefix, ".")
	if prefix == "" {
		return nil, nil
	}
	var under []plugin.Capability
	for _, c := range reg.Capabilities() {
		if strings.HasPrefix(c.ID, prefix+".") {
			under = append(under, c)
		}
	}
	refused := slices.DeleteFunc(reg.Refused(), func(f registry.Refused) bool {
		return !strings.HasPrefix(f.Capability.ID, prefix+".")
	})
	return under, refused
}

// listingView is catalogView, and what the list leaves out because rta refuses
// to run it.
func listingView(capabilities []plugin.Capability, refused []registry.Refused) view.View {
	return view.WithWarnings(catalogView(capabilities), refusedWarnings(refused))
}

func catalogView(capabilities []plugin.Capability) view.View {
	t := view.Table{Columns: []view.Column{
		{Name: "Capability"},
		{Name: "Safety", Kind: view.KindStatus},
		{Name: "Summary"},
	}}
	for _, c := range capabilities {
		t.Add(view.Plain(c.ID), view.Plain(string(c.Safety)), view.Plain(c.Summary))
	}
	t.Total = len(t.Rows)
	return t
}

// cardView is the page `rta explain <capability>` answers with: the card, and
// under it the same inputs as data.
//
// The card says what an input is in a sentence — "int, default 20, a value from
// 1 to 500 — how many to show" — which is what a person reads and what a
// script has to take apart: the type, the default, the range and the options
// were reachable from `-o json` only inside that string. The table carries
// them as cells, a shape every format already writes, so `jq` reads
// `.items[1].view.rows` and an agent reads the same rows over the wire. The
// sentence stays: it also says what no column holds (piped, widens, which
// variable, which tunnel field) and is the shorter read for a person.
func cardView(reg *registry.Registry, c plugin.Capability) view.View {
	return view.Sections{Items: []view.Section{
		{ID: "card", Title: "Card", View: cardOf(reg, c)},
		{ID: "inputs", Title: "Inputs", View: inputsTable(c, configSection(reg, c))},
	}}
}

// inputsTable is a capability's inputs as one row each, in the order it
// declares them, and the `--detail` switch the host adds to a capability that
// has a detailed view.
//
// The booleans are "true" or blank, so that a person reading the rows as
// records — which is what a narrow terminal gets — meets the facts that are
// there and not a column of "false"; a program reads blank as false. A bound is
// the declared number, or the duration as the plugin spelled it, never the
// sentence "from 1 to 500" the card writes. The config column is the key and,
// as on the card, never the value: what an operator has configured is theirs.
// The key whole, under section (configSection), as `rta config set` takes it:
// the column said `log.limit` under a card that said `plugins.git.log.limit`,
// and the short form was refused by the command the card's last line names.
func inputsTable(c plugin.Capability, section string) view.Table {
	t := view.Table{
		Columns: []view.Column{
			{Name: "Name"}, {Name: "Type"}, {Name: "Required"}, {Name: "Default"}, {Name: "Min"}, {Name: "Max"},
			{Name: "Options"}, {Name: "Config"}, {Name: "Positional"}, {Name: "Local"}, {Name: "Secret"}, {Name: "Help"},
		},
		Empty: "takes no inputs",
	}
	flag := func(on bool) string {
		if on {
			return "true"
		}
		return ""
	}
	for _, f := range c.Inputs {
		def := ""
		if f.Default != nil && fmt.Sprint(f.Default) != "" {
			def = fmt.Sprint(f.Default)
		}
		key := ""
		if f.Config != "" {
			key = section + "." + f.Config
		}
		t.Rows = append(t.Rows, []string{
			f.Name, string(f.Type), flag(f.Required), def, boundText(f.Min), boundText(f.Max),
			strings.Join(f.Options, "|"), key, flag(f.Positional), flag(f.Local),
			flag(f.Type == plugin.Secret || f.Type == plugin.SecretSlice), f.Help,
		})
	}
	if c.Detailed {
		t.Rows = append(t.Rows, []string{"detail", string(plugin.Bool), "", "false", "", "", "", "", "", "", "",
			toolcall.DetailHelp})
	}
	t.Total = len(t.Rows)
	return t
}

// boundText is a declared bound as a cell: a number as a person types it, a
// duration as it was written, and nothing for a bound that is not declared.
func boundText(bound any) string {
	switch b := bound.(type) {
	case nil:
		return ""
	case string:
		return b
	}
	return plugin.NumberText(bound)
}

// cardOf is the capability's card as pairs, which is also what the plugin
// documentation reads (docCard) without the table beside it.
func cardOf(reg *registry.Registry, c plugin.Capability) view.KeyValue {
	pairs := []view.Pair{
		{Key: "id", Value: c.ID},
		{Key: "summary", Value: c.Summary, Status: view.GradePlain},
		{Key: "safety", Value: string(c.Safety)},
		{Key: "idempotent", Value: fmt.Sprintf("%t", c.Idempotent)},
		{Key: "cli", Value: cliForm(c)},
		{Key: "mcp-tool", Value: toolName(c)},
	}
	// The class is the gate's, and a reveal is classed write so that every gate
	// treats it as the act it is while it changes nothing; this says which.
	if c.Reveals {
		pairs = append(pairs, view.Pair{Key: "reveals",
			Value: "the stored value itself, which becomes part of the caller's context; nothing is changed"})
	}
	// The safety class alone no longer says what an agent may do, so the
	// card has to say the rest of it. Not for a capability that is never a
	// tool: what a grant would cost an agent is not a fact about it, and a
	// row saying "a person must run rta grant allow" under a tool row saying
	// "none" sent readers to a command that refuses that grant as needless.
	//
	// Nor for one that asks for something only a person can give: it is a tool,
	// and no grant makes it answer.
	byHand, stuck := c.OperatorOnlyInput()
	switch {
	case c.HumanOnly:
	case stuck:
		pairs = append(pairs, view.Pair{Key: "over mcp", Value: "every call is refused — " + needsAPerson(byHand)})
	case grant.Required(c, ""):
		need := "yes — a person must run `rta grant allow " + c.ID + "`"
		if c.Scope != "" {
			need += ", optionally naming " + oneOf(c, c.Scope)
			for _, also := range c.ScopeAlso {
				need += " and " + oneOf(c, also)
			}
		}
		pairs = append(pairs, view.Pair{Key: "grant required (mcp)", Value: need})
	}
	// The other axis, and it is a property of the call rather than of the
	// capability: reaching any connection but the operator's base one always
	// needs a grant, whatever the safety class. Printed where somebody looking
	// up "how do I invoke this" will see it, since that is the same page they
	// consult to find out why an agent was refused.
	if plugin.Profilable(c) {
		profiles := "--profile <name> runs this against a configured connection"
		if !c.HumanOnly && !stuck {
			profiles += "; over MCP that always needs `rta grant allow " +
				plugin.Namespace(c.ID) + " --profile <name>`"
		}
		// And that a profile can do more than supply a default: `set:` is one the
		// caller can override, `only:` is the list a call cannot go outside, and
		// the keys of both are the config keys printed on the inputs below.
		profiles += "; `only:` in a profile's entry fences an input to the values it reaches"
		pairs = append(pairs, view.Pair{Key: "profiles", Value: profiles})
	}
	if c.Description != "" {
		pairs = append(pairs, view.Pair{Key: "description", Value: c.Description, Status: view.GradePlain})
	}
	for _, e := range c.Examples {
		pairs = append(pairs, view.Pair{Key: "example", Value: exampleLine(c, e)})
	}
	for _, f := range c.Inputs {
		detail := string(f.Type)
		switch {
		case f.Required:
			detail += ", required"
		case f.Piped:
			// Optional on one surface only, and the card is where somebody
			// looks up why an agent's call or a form insists on it.
			detail += ", read from a pipe on the CLI when left out"
			if f.Type.Sensitive() {
				detail += " or asked for at a terminal"
			}
			detail += ", required everywhere else"
		}
		// The block a form shows the input in, from the one function every
		// surface asks (inputgroup.Of), so a connection input a plugin never
		// grouped reads here as it is drawn there.
		if group := inputgroup.Of(c, f); group != "" {
			detail += ", group " + group
		}
		// An empty string is no default: the card said "string, default ,
		// local" for every input that takes nothing unless asked to, a blank
		// where "none" belongs on 334 of the first-party plugins' inputs.
		if f.Default != nil && fmt.Sprint(f.Default) != "" {
			detail += fmt.Sprintf(", default %v", f.Default)
		}
		if len(f.Options) > 0 {
			detail += ", one of: " + strings.Join(f.Options, "|")
		} else if f.Suggest != nil {
			detail += ", completes"
		}
		// In the refusal's own words, because the refusal sends people here:
		// "the range is declared: `rta explain net.listen` names it beside the
		// input", on a card that printed every other declared fact about the
		// input and not this one — so the one page named as the answer was
		// the page without it, and neither did --help have it.
		if bounds := f.Bounds(); bounds != "" {
			detail += ", a value " + bounds
		}
		if f.With != "" {
			detail += ", only with --" + f.With
		}
		// Said on the switch because it is the page an operator reads when a
		// profile fenced to an allowlist refuses a call: the refusal names this
		// input, and the reason is a fact about it that no other line states.
		if f.Widens != "" {
			detail += ", widens --" + f.Widens + " (refused while a profile fences it)"
		}
		// Said on the card the docs send an operator to, to learn whether this
		// plugin's CA can be read from where the CA is kept rather than from a
		// copy: only a setting declared so takes a reference.
		if f.File == plugin.FileCertificates {
			detail += ", a file of certificates, which a profile's secrets: can read for each call"
		}
		if f.Local {
			// Worth stating plainly: this input exists here and not over MCP,
			// which is otherwise a surprising asymmetry to discover by hand.
			detail += ", local (never offered to MCP callers)"
			if argvRefused(f) {
				detail += ", asked at a prompt on the CLI, which refuses it as a flag"
			}
			// The variable name too — but only for the inputs that actually
			// read one. A Local input is the way a plugin gets a credential and
			// "how do I give this thing its password" must be answerable from
			// the page describing it rather than from somebody's README. The
			// name, never the value.
			//
			// Gated on EnvFallback because Resolve is (resolve.go's env loop,
			// Local alone means "no remote caller may supply this", and
			// says nothing about where it comes from. Printing the variable for
			// every Local input was true while the two were the same set, and
			// Closing the credential-redirect hole made them different — marking
			// eleven connection inputs across
			// pg, s3 and vault Local without making them EnvFallback, on
			// purpose, because a field that merely chooses a destination must
			// not be fillable from an ambient variable. So `rta explain
			// pg.status` began telling operators that --host comes from
			// $RTA_PG_HOST, which nothing reads. A page that documents a
			// credential channel that does not exist is worse than one that
			// omits it: it is the page somebody consults when the connection is
			// already failing.
			if f.EnvFallback {
				detail += ", from $" + plugin.LocalEnvVar(c.ID, f.Name)
				// Held to the rule above: a dev build is never handed a login, so
				// its card names none.
				ns := plugin.Namespace(c.ID)
				program, fills := plugin.LoginProgram(ns)
				if o, known := reg.Origin(ns); program != "" && fills == f.Name && known && !o.Dev {
					detail += ", or " + program + "'s login once `rta login " + ns + "` has turned it on"
				}
			}
		}
		if f.Config != "" {
			// The key, and where to write it — never the value. What an
			// operator has configured is theirs; this answers "why did that
			// host appear?" and "where do I change it?", which are the two
			// questions, and neither of them needs the value echoed onto a
			// terminal that may be shared.
			detail += ", from config " + configSection(reg, c) + "." + f.Config
			// The line above is the plugin's own section, which fills any input
			// that names a key. A profile's `set:` is the other source an operator
			// reads off this card, and for the record this capability works on it
			// is not one: a grant is checked against what the call names, so the
			// call names it — `kube.pod.list` under a profile that states a
			// namespace still reads the context's own.
			if plugin.IsScope(c, f) && plugin.Profilable(c) {
				detail += ", the scope — a call names it, and a profile's `set:` never fills it"
			}
		}
		// The other source an operator did not type anywhere, and the one most
		// likely to surprise: run inside a clone, a forge capability reads that
		// clone's repository. Said beside the config key it outranks, with the
		// input whose server the remote has to be on, since that is the whole
		// of why one clone fills it and another does not.
		if plugin.CheckoutFills(c, f) {
			detail += ", from a remote of the git checkout rta runs in that is on the server " +
				plugin.CheckoutServerInput(c) + " names, before the config"
		}
		if f.Endpoint != plugin.EndpointNone {
			// Named on the same page and for the same reason the config key
			// is: this answers "why did that host appear?" for the one source
			// an operator did not type anywhere. A profile stating a `kube:`
			// coordinate overwrites this input with an address rta computed,
			// and an input silently overwritten by the host is the kind of
			// thing somebody discovers by wondering why their `set: host` did
			// nothing.
			detail += ", filled by a profile's tunnel (the forward's " + string(f.Endpoint) + ")"
		}
		if f.Help != "" {
			detail += " — " + f.Help
		}
		pairs = append(pairs, view.Pair{Key: "input:" + f.Name, Value: detail})
	}
	// Where that block goes, once, rather than on every line that names it.
	// This card already answers "why did that host appear?" and "what do I
	// write?"; without the path it does not answer "into which file", and an
	// operator had to run `rta doctor` for the third of the three questions.
	// Only when something here can actually read a file. The file is the one
	// `config set` on the line below would write, which is the drop-in that
	// states the section when one does.
	for _, f := range c.Inputs {
		if f.Config != "" {
			pairs = append(pairs, view.Pair{Key: "config file", Value: configFileOf(configSection(reg, c))})
			if line := configSetLine(reg, configSection(reg, c)+"."+f.Config); line != "" {
				pairs = append(pairs, view.Pair{Key: "set a key", Value: line})
			}
			break
		}
	}
	// What the TUI does with a result of this capability, read back from the
	// declaration: the card is the authoritative reference, so a key a plugin
	// declares has to be findable here without opening the TUI, and an
	// author sees their own declaration the way an operator meets it.
	for _, a := range c.Actions {
		detail := a.Label + " → " + a.Target
		key := "action:" + a.Key
		switch {
		case a.Section != "":
			// One key per list of a page: enter opens a different record
			// from each, so the key alone would name two rows of the card.
			detail += ", from a " + string(a.Source) + " of section " + a.Section
			key += " (" + a.Section + ")"
		case a.Source == plugin.ActionRow && len(sectionsBinding(c, a.Key)) > 0:
			// The same key bound on a section too: the card says which list each
			// answers, and this one never answers the rows of those sections
			// (plugin.Action.Section).
			detail += ", from a row of the answer's only list, outside section " + strings.Join(sectionsBinding(c, a.Key), " or ")
		case a.Source == plugin.ActionNode && len(sectionsBinding(c, a.Key)) > 0:
			detail += ", from a node of the answer's only tree, outside section " + strings.Join(sectionsBinding(c, a.Key), " or ")
		case a.Source == plugin.ActionRow:
			detail += ", from the row"
		case a.Source == plugin.ActionNode:
			detail += ", from the node"
		case a.Source == plugin.ActionSelf:
			detail += ", from this record"
		}
		switch {
		case a.Bare:
			detail += ", without a form"
			if target, ok := reg.Capability(a.Target); ok && target.Safety == plugin.Destructive {
				detail += ", once a page showing the call is confirmed"
			}
		case a.Confirm:
			detail += ", once a line saying what it does is confirmed"
		}
		for _, input := range slices.Sorted(maps.Keys(a.Seed)) {
			switch column := a.Seed[input]; column {
			case plugin.NoColumn:
				detail += ", " + input + " left alone"
			case plugin.FromPage:
				detail += ", " + input + " as this page was given it"
			default:
				detail += fmt.Sprintf(", %s read from %q", input, column)
			}
		}
		if a.Under != "" {
			detail += ", beneath " + a.Under
		}
		pairs = append(pairs, view.Pair{Key: key, Value: detail, Status: view.GradePlain})
	}
	for _, tg := range c.Toggles {
		pairs = append(pairs, view.Pair{Key: "toggle:" + tg.Key, Value: tg.Label + " — flips --" + tg.Input + " and runs again", Status: view.GradePlain})
	}
	if c.Copy != "" {
		pairs = append(pairs, view.Pair{Key: "copy", Value: "c copies " + c.Copy})
	}
	if c.Live {
		pairs = append(pairs, view.Pair{Key: "live", Value: "re-run on screen every few seconds while it is open"})
	}
	pairs = append(pairs, dashboardRow(reg, c))
	if c.Flash {
		pairs = append(pairs, view.Pair{Key: "flash", Value: "answers with a confirmation the launching view shows on its footer"})
	}
	if c.Detailed {
		// The card is the third surface that has to agree about --detail. The
		// tool description advertises it in CLI syntax and the MCP schema
		// publishes it as a boolean, while the one place a person or an agent
		// is sent to find out how to invoke a capability said nothing at all
		// — so `rta explain sys.overview` described a capability whose
		// richest view did not appear to exist. Worded exactly like the
		// schema's description, since the disagreement is the bug.
		pairs = append(pairs, view.Pair{
			Key:   "input:detail",
			Value: string(plugin.Bool) + ", default false — " + toolcall.DetailHelp,
		})
	}
	return view.KeyValue{Pairs: pairs}
}

// oneOf is the input a grant narrows to, as "one key", or "one of the
// targets" for an input that holds a list: cert.expiry takes several hosts and
// a grant names one of them, and "one targets" read as a misprint.
func oneOf(c plugin.Capability, name string) string {
	for _, f := range c.Inputs {
		if f.Name == name && (f.Type == plugin.StringSlice || f.Type == plugin.SecretSlice) {
			return "one of the " + name
		}
	}
	return "one " + name
}

// dashboardRow says what the TUI's landing screen does with this capability:
// whether it runs unasked, why not when it does not, and at what pace once
// somebody adds it. Three declaration facts decide that — the safety class,
// NoPreview, and whether every required input has a default — plus the
// pace, and none of the four was on the card by that name, so the tile
// behaviour of eol.watch or pkg.overview was invisible without reading the
// source. The way on is spelled as the command rather than the config key,
// because the command is what a person can type from here.
func dashboardRow(reg *registry.Registry, c plugin.Capability) view.Pair {
	// A capability that reveals a stored value is above Read for the value it
	// hands over, not for a change it makes: kv.get's card said "reveals …
	// nothing is changed" and then "this mutates" a few lines down.
	if c.Safety != plugin.Read && c.Reveals {
		return view.Pair{Key: "dashboard",
			Value: "never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value"}
	}
	if c.Safety != plugin.Read {
		return view.Pair{Key: "dashboard",
			Value: "never a tile — a tile runs on a timer with no confirmation, and this mutates"}
	}
	asks := "`rta dashboard add " + c.ID + " --ask`, or + on it in the TUI,"
	// Before the line offering a bare `rta dashboard add`, which refuses this one
	// (tileCanRunUnasked): codec.jwt's card offered it all the same.
	if credential := tui.Untileable(c); len(credential) > 0 {
		return view.Pair{Key: "dashboard",
			Value: "only a tile that asks — it reads " + strings.Join(credential, ", ") +
				", a credential only the caller gives, and no entry may hold; " + asks + " puts one there, which asks for it on enter"}
	}
	every := "every " + pace(c.Pace())
	if c.Keep {
		every += ", its last answer kept on this machine for the next start of the TUI"
	}
	add := "`rta dashboard add " + c.ID + "`, or + on it in the TUI,"
	// And the add it takes, when a bare one is refused (tileCanRunUnasked):
	// debug.ansi's card offered `rta dashboard add debug.ansi`, which wrote a
	// tile answering "no text to explain" on every refresh, and is refused
	// now its text is declared Piped. + in the TUI has nowhere to state it, and
	// adds a tile that asks, so it is offered beside `--ask` and not here.
	either := ""
	if missing := tui.MissingInputs(c, nil, plugin.Profilable(c)); len(missing) > 0 {
		add = "`rta dashboard add " + c.ID
		for _, name := range missing {
			add += " --with " + name + "=…"
		}
		add += "`"
		either = "; " + asks + " puts one there that never runs by itself and asks for " + strings.Join(missing, ", ") + " on enter"
	}
	if why := tui.Unasked(c); why != "" {
		return view.Pair{Key: "dashboard",
			Value: "not on the automatic dashboard — " + why + "; " + add + " puts it there, re-run " + every + either}
	}
	for _, p := range reg.Plugins() {
		if p.Name != plugin.Namespace(c.ID) {
			continue
		}
		added := "a tile when added (" + strings.TrimSuffix(add, ",") + "), re-run " + every + "; "
		switch id, ok := tui.TileFor(reg, p); {
		case !ok:
			// The host leaves the tile of gen and of fs off the landing screen, and puts
			// no other in its place.
			return view.Pair{Key: "dashboard", Value: added + tui.NoTileReason(p)}
		case id != c.ID:
			return view.Pair{Key: "dashboard", Value: added + "the automatic dashboard shows " + id + " for this plugin"}
		}
	}
	return view.Pair{Key: "dashboard", Value: "this plugin's automatic tile, re-run " + every}
}

// pace writes a tile's interval the way a person does — 2h, 90m — and
// falls back to Go's own spelling for anything less round.
func pace(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

// cliForm renders the canonical shell invocation for a capability: its
// arguments in the order the command line binds them (Capability.Arguments),
// then its flags in the order it declares them.
func cliForm(c plugin.Capability) string {
	parts := append([]string{"rta"}, c.Words()...)
	for _, f := range c.Arguments() {
		parts = append(parts, argumentSlot(f))
	}
	for _, f := range c.Inputs {
		switch {
		case f.Positional, argvRefused(f):
		case requiredOnCommandLine(f):
			parts = append(parts, strings.TrimSpace("--"+f.Name+" "+valuePlaceholder(f)))
		default:
			parts = append(parts, "["+strings.TrimSpace("--"+f.Name+" "+valuePlaceholder(f))+"]")
		}
	}
	// --detail is a host flag rather than a declared input, which is why the
	// loop above cannot see it and why the invocation this card prints was
	// missing the flag its own description advertises. No value placeholder:
	// pflag registers it as a valueless bool, so `--detail true` is a parse
	// error where `--detail` is the whole thing.
	if c.Detailed {
		parts = append(parts, "[--detail]")
	}
	return strings.Join(parts, " ")
}

// valuePlaceholder is what follows a flag on a command line to stand for its
// value: the type of one, `<int>`, `<secret>`. A switch has none, because it is
// on by being named and `--cores true` is refused as an unexpected argument
// (switchValueHint), and a flag that is given again for each value, or takes a
// list, is a value and three dots. The dots are the repeat, and `value` the
// element: a list of strings reads the same whatever the strings are.
func valuePlaceholder(f plugin.Field) string {
	switch f.Type {
	case plugin.Bool:
		return ""
	case plugin.StringSlice:
		return "<value>..."
	case plugin.SecretSlice:
		return "<secret>..."
	}
	return fmt.Sprintf("<%s>", f.Type)
}

// commandHint is where a command of rta is described, for an id that spells one: `mcp`,
// `plugin.upgrade`. "" for every other, a plugin's own among them, whose capabilities are
// listed before anything is said not to be found.
func commandHint(root *cobra.Command, id string) string {
	words := strings.Split(id, ".")
	found, rest, err := root.Find(words)
	if err != nil || found == root || len(rest) > 0 || !found.IsAvailableCommand() {
		return ""
	}
	return "`" + found.CommandPath() + "` is a command and not a capability: `" +
		found.CommandPath() + " --help` says what it does"
}

// capabilityNotFound returns a coded error with closest-match suggestions.
func capabilityNotFound(reg *registry.Registry, id string) *view.Error {
	if f, ok := reg.RefusedCapability(id); ok {
		return f.Refusal()
	}
	caps := reg.Capabilities()
	e := view.Errorf("core.capability.unknown", "unknown capability %q", id)
	if hint, ok := missingPluginHint(caps, id); ok {
		return e.WithHint(hint)
	}
	var ids []string
	for _, at := range match.Offer(id, capabilityItems(caps), 3) {
		ids = append(ids, caps[at].ID)
	}
	if name, hint, ok := pluginGuess(loadedIn(caps), plugin.Namespace(id)); ok {
		return e.WithHint(near.Asked(append(ids, name)...) + " " + hint)
	}
	if len(ids) == 0 {
		return e.WithHint("run `rta explain` to list all capabilities")
	}
	return e.WithHint(near.Asked(ids...))
}

// capabilityItems is the catalogue as the matcher reads it, in the registry's
// order, which is the order equal scores keep.
func capabilityItems(caps []plugin.Capability) []match.Item {
	items := make([]match.Item, len(caps))
	for i, c := range caps {
		items[i] = match.Item{ID: c.ID, Summary: c.Summary, Keywords: c.Keywords}
	}
	return items
}

// needsAPerson says why no agent can call a capability that takes f, an input
// nobody but the person at the terminal can give (plugin.Capability.OperatorOnlyInput).
func needsAPerson(f plugin.Field) string {
	return "needs " + f.Name + ", which only the person at the terminal can give"
}

// toolName is what an agent would call this by, or the reason it cannot.
func toolName(c plugin.Capability) string {
	if c.HumanOnly {
		return "none — for the person at the terminal, never an agent"
	}
	return plugin.ToolName(c.ID)
}

// sectionsBinding are the sections whose rows c binds key on, in declaration
// order.
func sectionsBinding(c plugin.Capability, key string) []string {
	var out []string
	for _, a := range c.Actions {
		if a.Key == key && a.Section != "" {
			out = append(out, a.Section)
		}
	}
	return out
}

// configSection names the config block this capability's plugin reads,
// spelled the way an operator has to write it: bare for a built-in, and
// pinned to the artifact for anything found on $PATH — the same grammar
// `rta plugin trust` uses, and the same reason.
func configSection(reg *registry.Registry, c plugin.Capability) string {
	words := c.Words()
	if len(words) == 0 {
		return "plugins"
	}
	ns := words[0]
	if o, ok := reg.Origin(ns); ok && o.External() {
		return "plugins." + ns + "@" + o.Short()
	}
	return "plugins." + ns
}
