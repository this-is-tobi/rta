package hook

// This file is the rta commands that decide what agents may do. Run by an
// agent from its shell, the rta_commands rule tells of each, to the person
// and the agent. It never stops one: rta's guard holds them already — a
// grant takes the person's passphrase, a store's key is the person's — and
// what the rule adds is the person hearing that an agent tried, and the
// agent hearing that the command is not its to run, before it asks the
// person to type a passphrase it should not have asked for.

import (
	"slices"
	"strings"
	"sync"
)

// RTACommand is one command the rule tells of: its words after `rta`, and
// the argument it is told with, as the docs write it.
type RTACommand struct {
	Path, Arg string
}

// RTACommands are the commands rta_commands tells of, for the test that holds
// them to the command tree.
func RTACommands() []RTACommand { return slices.Clone(rtaCommands()) }

// rtaCommands are the commands rta_commands tells of, as `rta <Path>` runs
// each: those that change what a grant reaches or who may give one, what rta
// trusts and how it holds a plugin, and the record of what agents did. One
// that only shows what was decided (rta grant list, rta kv recipients)
// decides nothing, and is not one; nor is one that changes only how rta
// looks, which is why config set is told only for the keys below.
var rtaCommands = sync.OnceValue(func() []RTACommand {
	var out []RTACommand
	for _, g := range []struct{ group, verbs string }{
		{"grant", "allow issue renew revoke"},
		{"grant guard", "on off remote"},
		{"agent", "approve deny watch"},
		{"lock", "add rm"},
		// A server an agent registers is handed an entry of the store, and its
		// answers go to that agent.
		{"mcp", "add"},
		{"kv", "copy edit expose init rekey rename restore rm set unexpose"},
		{"plugin", "trust untrust install upgrade rm"},
		{"plugin access", "add rm"},
		{"pkg", "upgrade"},
		{"operator", "init"},
		{"hook", "uninstall"},
		{"hook rules", "set"},
		{"policy", "init require"},
		// A profile is where a grant on it reaches: one repointed keeps
		// its credential and hands it to the new endpoint.
		{"profile", "set rm repin"},
		{"config", "edit repin"},
	} {
		for _, verb := range strings.Fields(g.verbs) {
			out = append(out, RTACommand{Path: g.group + " " + verb})
		}
	}
	// The keys that decide what agents may do: the hooks' rules and how
	// long their record is kept, the plugins' confinement, the clusters
	// they reach, and a plugin's own settings, which may name an endpoint.
	for _, key := range []string{"hooks.<key>", "confine", "kubeconfig", "plugins.<key>"} {
		out = append(out, RTACommand{Path: "config set", Arg: key}, RTACommand{Path: "config unset", Arg: key})
	}
	// Alone, rta use only says which environment is on. With one, it moves
	// a grant that names no profile onto that environment's connections. And rta
	// login alone lists: with a plugin it makes every rta command run on this
	// machine, an agent's in its shell among them, act with a person's own login,
	// which rta logout takes back.
	return append(out, RTACommand{Path: "use", Arg: "<profile>"}, RTACommand{Path: "login", Arg: "<plugin>"},
		RTACommand{Path: "logout"})
})

// rtaCommandOf is the first of a command's simple commands that decides what
// agents may do, as `rta <path>` names it, read through what only runs it
// (sudo, env, xargs, sh -c); "" when there is none.
func rtaCommandOf(cs []shellCommand) string {
	for _, c := range cs {
		words, _ := programOf(c.words)
		if len(words) == 0 || programName(words[0]) != "rta" {
			continue
		}
		for _, cmd := range rtaCommands() {
			if cmd.namedIn(words[1:]) {
				return "rta " + cmd.Path
			}
		}
	}
	return ""
}

// namedIn reports whether args, the words after `rta`, run this command: its
// words in order, then the argument it is told with when it has one.
//
// A flag's value comes apart from it as often as not (`--ttl 1h`), and which
// flags take one is each command's own, which the receiver does not load. So
// a word after a flag is read both ways, as its value and as the next word
// looked for, and either reading that names the command is enough: a tell too
// many costs the person a line, and one missed costs them hearing that an
// agent ran the command. Any other word that is not the next one looked for
// ends that reading. The readings are walked side by side, as how far each has
// got, a bit each, so a line of many flags costs one pass and not one per
// combination.
func (c RTACommand) namedIn(args []string) bool {
	words := strings.Fields(c.Path)
	// Bit n is a reading that looks for the n-th word, and past the last one
	// for the argument. valued are those the word before was a flag in, which
	// may take this one.
	readings, valued := uint(1), uint(0)
	flags := true
	for _, a := range args {
		if flags && len(a) > 1 && a[0] == '-' {
			readings, valued = readings|valued, 0
			switch {
			case a == "--":
				flags = false
			case !strings.Contains(a, "="):
				readings, valued = 0, readings
			}
			continue
		}
		after := valued
		for next := range len(words) + 1 {
			if (readings|valued)&(1<<next) == 0 {
				continue
			}
			switch {
			case next < len(words) && a == words[next]:
				if next+1 == len(words) && c.Arg == "" {
					return true
				}
				after |= 1 << (next + 1)
			case next == len(words) && c.takes(a):
				return true
			}
		}
		if after == 0 {
			return false
		}
		readings, valued = after, 0
	}
	return false
}

// takes says whether word is the argument the command is told with: the Arg
// itself, or, where the Arg holds a <placeholder>, any word that starts as it
// does — hooks.rules.<rule> takes hooks.rules.secret.
func (c RTACommand) takes(word string) bool {
	if prefix, _, family := strings.Cut(c.Arg, "<"); family {
		return strings.HasPrefix(word, prefix)
	}
	return word == c.Arg
}
