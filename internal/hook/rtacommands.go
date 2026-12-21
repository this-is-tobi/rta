package hook

// This file is the rta commands that decide what agents may do. Run by an
// agent from its shell, the rta_commands rule tells of each, to the person
// and the agent. It never stops one: rta's guard holds them already — a
// grant takes the person's passphrase, a store's key is the person's — and
// what the rule adds is the person hearing that an agent tried, and the
// agent hearing that the command is not its to run, before it asks the
// person to type a passphrase it should not have asked for.

import (
	"path"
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
		{"agent", "approve deny"},
		{"lock", "add rm"},
		{"kv", "copy edit init rekey rename restore rm set"},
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
	// a grant that names no profile onto that environment's connections.
	return append(out, RTACommand{Path: "use", Arg: "<profile>"})
})

// rtaCommandOf is the first command of line that decides what agents may
// do, as `rta <path>` names it, read through what only runs it (sudo, env,
// xargs, sh -c); "" when there is none.
func rtaCommandOf(line string) string {
	for _, c := range commands(line) {
		words, _ := programOf(c.words)
		if len(words) == 0 || path.Base(words[0]) != "rta" {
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
// ends that reading. The readings are walked side by side, as states of how
// far each has got, so a line of many flags costs one pass and not one per
// combination.
func (c RTACommand) namedIn(args []string) bool {
	words := strings.Fields(c.Path)
	type reading struct {
		next      int  // the index of the word looked for; len(words) looks for the argument
		valueNext bool // the word before was a flag, which may take this one
	}
	readings := map[reading]bool{{}: true}
	flags := true
	for _, a := range args {
		if flags && a == "--" {
			flags = false
			readings = settle(readings, func(r reading) reading { return reading{next: r.next} })
			continue
		}
		if flags && len(a) > 1 && a[0] == '-' {
			valued := !strings.Contains(a, "=")
			readings = settle(readings, func(r reading) reading { return reading{next: r.next, valueNext: valued} })
			continue
		}
		after := map[reading]bool{}
		for r := range readings {
			if r.valueNext {
				after[reading{next: r.next}] = true
			}
			switch {
			case r.next < len(words) && a == words[r.next]:
				if r.next+1 == len(words) && c.Arg == "" {
					return true
				}
				after[reading{next: r.next + 1}] = true
			case r.next == len(words) && c.takes(a):
				return true
			}
		}
		if len(after) == 0 {
			return false
		}
		readings = after
	}
	return false
}

// settle is every reading moved on by step.
func settle[R comparable](readings map[R]bool, step func(R) R) map[R]bool {
	out := make(map[R]bool, len(readings))
	for r := range readings {
		out[step(r)] = true
	}
	return out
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
