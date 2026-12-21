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
	"strings"
	"sync"
)

// rtaCommand is one command the rule tells of: its words after `rta`, and,
// for config set and unset, the start of the keys it is told for.
type rtaCommand struct {
	Path, Key string
}

// rtaCommands are the commands rta_commands tells of, as `rta <Path>` runs
// each. One that only shows what was decided (rta grant list, rta kv
// recipients) decides nothing, and is not one.
var rtaCommands = sync.OnceValue(func() []rtaCommand {
	var out []rtaCommand
	for _, g := range []struct{ group, verbs string }{
		{"grant", "allow guard issue renew revoke"},
		{"agent", "approve deny"},
		{"lock", "add rm"},
		{"kv", "copy edit init rekey rename restore rm set"},
		{"plugin", "trust install upgrade access"},
		{"pkg", "upgrade"},
		{"operator", "init"},
		{"hook", "uninstall"},
	} {
		for _, verb := range strings.Fields(g.verbs) {
			out = append(out, rtaCommand{Path: g.group + " " + verb})
		}
	}
	return append(out, rtaCommand{Path: "hook rules set"},
		rtaCommand{Path: "config set", Key: "hooks.rules."}, rtaCommand{Path: "config unset", Key: "hooks.rules."})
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
		pos := positionals(words[1:], "-o", "--output")
		for _, cmd := range rtaCommands() {
			n := len(strings.Fields(cmd.Path))
			if len(pos) < n || strings.Join(pos[:n], " ") != cmd.Path {
				continue
			}
			if cmd.Key != "" && (len(pos) <= n || !strings.HasPrefix(pos[n], cmd.Key)) {
				continue
			}
			return "rta " + cmd.Path
		}
	}
	return ""
}
