package app

import (
	"cmp"
	"regexp"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// argDoc is one positional argument as help should describe it.
type argDoc struct {
	Name string
	Help string
}

// argWrapWidth is where a row breaks, chosen to be narrower than the terminal
// widths lipgloss will re-wrap this text at rather than to match any of them.
// The help renderer hangs these rows again at the terminal's own width
// (helper.arguments), so this is the width they are written at, not the one
// they are read at.
const argWrapWidth = 88

// argumentsBlock renders the section that documents a command's positional
// arguments, for appending to its Long text.
//
// Long, rather than a section of its own, because it travels with the text:
// the same sentences are what a person reads under --help and what an agent
// reads in the tool's description. The block goes at the end of Long, so it
// renders immediately above the usage line.
func argumentsBlock(args []argDoc) string { return hangingBlock(argumentsHeading, args) }

// The blocks of a long text that help draws as sections of their own, by the line
// each opens with.
const (
	argumentsHeading = "Arguments:"
	keysHeading      = "Keys:"
)

// hangingBlock is a heading over names, each with its text hanging beside it.
func hangingBlock(heading string, args []argDoc) string {
	described := make([]argDoc, 0, len(args))
	width := 0
	for _, a := range args {
		if a.Help == "" {
			continue
		}
		described = append(described, a)
		width = max(width, len(a.Name))
	}
	if len(described) == 0 {
		return ""
	}
	indent := 2 + width + 2
	var b strings.Builder
	b.WriteString(heading)
	for _, a := range described {
		head := "  " + a.Name + strings.Repeat(" ", width-len(a.Name)+2)
		for i, line := range wrapWords(a.Help, argWrapWidth-indent) {
			if i == 0 {
				b.WriteString("\n" + head + line)
				continue
			}
			b.WriteString("\n" + strings.Repeat(" ", indent) + line)
		}
	}
	return b.String()
}

// backticked is a word in backticks that could be the name of an input.
var backticked = regexp.MustCompile("`([a-z][a-z0-9-]*)`")

// cliProse is a capability's prose as the command line says it. A description
// is written once for every surface, and an input in it is a word in backticks:
// `detail`, `ttl`, `max-uses`. That is the name an agent gives it, and on the
// command line it is a flag — `--detail`, `--ttl` — which is what a person
// types and what the usage line beside it shows. 57 help pages named their
// inputs bare, so the one place that said how to ask for the detail did not say
// how to type it.
//
// Only a flag is spelled with its dashes. A positional input is given by its
// place, and the word in backticks is left as the sentence has it. The
// capability's own text (Description) is not touched: it is what an agent reads.
func cliProse(c plugin.Capability, text string) string {
	flags := map[string]bool{}
	for _, f := range c.Inputs {
		if !f.Positional && !argvRefused(f) {
			flags[f.Name] = true
		}
	}
	// The host's own flag, which no declaration lists (attach adds it).
	if c.Detailed {
		flags["detail"] = true
	}
	if len(flags) == 0 {
		return text
	}
	return backticked.ReplaceAllStringFunc(text, func(m string) string {
		if name := m[1 : len(m)-1]; flags[name] {
			return "`--" + name + "`"
		}
		return m
	})
}

// withArguments appends the block to a command's long text. The one joiner
// both sources go through: capability commands, whose descriptions come from
// the inputs they already declare, and the hand-written trees, whose
// descriptions are spelled out in documentArguments' table because they have
// no Inputs to read.
func withArguments(long string, args []argDoc) string {
	block := argumentsBlock(args)
	switch {
	case block == "":
		return long
	case long == "":
		return block
	default:
		return long + "\n\n" + block
	}
}

// documentArgs gives one hand-written command the arguments section a
// capability command gets from its Inputs.
//
// Seeded from Short when there is no Long, because help draws
// cmp.Or(Long, Short): a command that had only a summary would otherwise trade
// it for the block, documenting the argument by deleting the sentence saying
// what the command is.
func documentArgs(cmd *cobra.Command, args ...argDoc) {
	cmd.Long = withArguments(cmp.Or(cmd.Long, cmd.Short), args)
}

// documentArguments describes the positional arguments of the commands that
// are written by hand rather than materialized from a capability. They declare
// no Inputs, so unlike the 107 capability commands there is nothing to derive
// and the sentences are written here.
//
// A pass over the finished tree, keyed by command path, for the same reason
// describeGroups is one: several of these commands are returned as literals
// with no variable to hang a call off, they are assembled across five files,
// and keeping the descriptions in one table is what lets a reader check them
// against each other. TestEveryCommandWithAnArgumentDocumentsIt fails when a
// new command with an argument is not in it.
func documentArguments(root *cobra.Command) {
	known := mcpClients()
	clients := make([]string, 0, len(known))
	for _, c := range known {
		clients = append(clients, c.Name)
	}
	sort.Strings(clients)

	table := map[string][]argDoc{
		"rta explain": {{"capability", "capability ID to print in full, e.g. sys.cpu — omit to list every one, or give a plugin (sys) to list its own"}},
		"rta kv exec": {
			{"key...", "entry of the store to give the command, or var=key to choose the variable it is given as"},
			{"command", "command to run, after --, with its arguments"},
		},
		"rta kv headers": {{"header...", "header as curl takes it, with an entry of the store in braces: 'Authorization: Bearer {api-token}'"}},
		"rta mcp install": {{"client",
			"MCP client to register rta in: " + strings.Join(clients, ", ")}},
		"rta mcp add": {
			{"client", "MCP client to register the server in: " + strings.Join(clients, ", ")},
			{"name", "name to register it under"},
			{"command", "command that starts the server, after --, with its arguments"},
		},
		"rta hook install": {{"cli...",
			"AI CLI to put rta's hooks into: " + strings.Join(cliNames(installableCLIs()), ", ") +
				" — omit for every one found here"}},
		"rta hook uninstall": {{"cli...", "AI CLI to take rta's hooks out of — omit for every one"}},
		"rta hook rules set": {
			{"rule", "rule to set: " + strings.Join(config.HookRuleNames(), ", ")},
			{"off|tell|ask", "off only records; tell tells before a call the rule fires on, each rule to whom " +
				"it is for; ask, for rule_of_two only, asks you in the CLI's own prompt"},
		},
		"rta hook rules check": {{"command...", "command line to try, after -- (--mcp, --web or --read name another call)"}},
		"rta plugin access add": {
			{"name", "plugin to give access to"},
			{"location...", "credential locations it may read, from the ones that plugin declares — " +
				"omit for everything it declares"},
		},
		"rta plugin dev": {{"dir", "directory holding the plugin's source (default: the current directory)"}},
		"rta plugin access rm": {
			{"name", "plugin to take access back from"},
			{"location...", "locations to take back — omit for every one it was given"},
		},
		"rta plugin doc": {{"binary", "path to the plugin binary, run sandboxed to read its declaration"}},
		"rta plugin index add": {
			{"name", "name to attach the index under — `official` is reserved for the first-party one"},
			{"repository", "git repository to clone — omit only for `official`, which rta knows by name"},
		},
		"rta plugin index rm":     {{"name", "index to detach"}},
		"rta plugin index update": {{"name", "index to bring up to date — omit for every attached index"}},
		"rta plugin install": {{"name | index/name",
			"plugin to install, qualified with an index when more than one claims the name"}},
		"rta plugin manifest": {{"binary", "path to the plugin binary, run sandboxed to read its declaration"}},
		"rta plugin new": {{"name",
			"namespace for the new plugin: it becomes `rta <name> ...` and prefixes every capability ID"}},
		"rta plugin rm":     {{"name", "managed plugin to uninstall"}},
		"rta plugin search": {{"term", "text to match against what the indexes claim — omit to list everything"}},
		"rta plugin trust":  {{"name", "discovered plugin to approve — omit to list what was found and not run"}},
		"rta plugin untrust": {{"name|digest",
			"plugin name to withdraw every approval under, or a digest prefix for one artifact"}},
		"rta plugin upgrade": {{"name", "managed plugin to move to what its index now claims"}},
		"rta profile repin": {{"profile",
			"profile to repin — omit with --all for every profile holding an entry for the plugin"}},
		"rta profile rm":   {{"profile", "environment to remove, or to remove one plugin from with --plugin"}},
		"rta profile set":  {{"profile", "environment to create or update"}},
		"rta profile show": {{"profile", "environment to describe, or name/instance for one connection in it"}},
		"rta dashboard add": {{"capability",
			"capability to put on the landing screen, e.g. kube.overview — a read, since a tile runs unasked"}},
		"rta dashboard rm": {{"capability",
			"capability whose added tile to take down — with --profile when it was added against several"}},
		"rta dashboard hide": {{"capability",
			"automatic tile to hide, or with --profile the one panel of an expanded entry"}},
		"rta dashboard unhide": {{"capability",
			"hidden tile to bring back, or with --profile the one panel"}},
		"rta use":    {{"profile", "environment to switch to — omit to print what is on"}},
		"rta login":  {{"plugin", "github or gitlab — omit to list who is signed in and what is used"}},
		"rta logout": {{"plugin", "github or gitlab, or --all for both"}},
	}

	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if args, ok := table[c.CommandPath()]; ok {
			documentArgs(c, args...)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}

// capabilityArgs describes a capability's positionals from what it already
// declared. flagUsage, rather than Field.Help directly, so a positional with a
// closed set reads "one of: a|b|c" exactly as the same input would if it were
// a flag. A positional cannot realistically be Local && EnvFallback, but
// taking c keeps flagUsage to one function rather than two — the same shape
// declareCompletion(cmd, c, positionals) already takes.
func capabilityArgs(c plugin.Capability, positionals []plugin.Field) []argDoc {
	out := make([]argDoc, 0, len(positionals))
	for _, f := range positionals {
		out = append(out, argDoc{Name: f.Name, Help: flagUsage(c, f)})
	}
	return out
}

// wrapWords breaks s on spaces so no line exceeds width display columns. A
// single word longer than width keeps its own line rather than being cut:
// these are hostnames, URL schemes and capability IDs, and a reader can scroll
// but cannot restore a character that was dropped mid-token.
func wrapWords(s string, width int) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	lines := []string{words[0]}
	for _, w := range words[1:] {
		last := len(lines) - 1
		if ansi.StringWidth(lines[last])+1+ansi.StringWidth(w) <= width {
			lines[last] += " " + w
			continue
		}
		lines = append(lines, w)
	}
	return lines
}
