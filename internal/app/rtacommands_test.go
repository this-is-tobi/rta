package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/hook"
)

// decidesNothing are the hand-written commands that write and that the
// rta_commands rule does not tell of, each with why: what they change is not
// what agents may do. A new command that writes is told of, or named here,
// so that nobody adds `rta policy` beside `rta grant` again and leaves the
// rule silent about it.
var decidesNothing = map[string]string{
	"rta dashboard add":       "the person's own screen",
	"rta dashboard hide":      "the person's own screen",
	"rta dashboard rm":        "the person's own screen",
	"rta dashboard unhide":    "the person's own screen",
	"rta hook install":        "puts in the hooks that record and tell; what they answer is hooks.rules, told of when set",
	"rta init":                "connects agent clients, which start with the reads that aim nowhere they choose, and shell completion",
	"rta mcp install":         "connects an agent client, which starts with the reads that aim nowhere it chooses",
	"rta mcp ring":            "one notification on the person's own desktop",
	"rta plugin dev":          "builds a plugin and runs it for one command; nothing is installed or trusted",
	"rta plugin new":          "writes a new plugin's source; nothing runs or is trusted",
	"rta plugin prune":        "removes builds nothing is pinned to; what runs is unchanged",
	"rta plugin index add":    "where plugins are found: trusting one binds to its digest, at plugin trust or install",
	"rta plugin index rm":     "where plugins are found: trusting one binds to its digest, at plugin trust or install",
	"rta plugin index update": "where plugins are found: trusting one binds to its digest, at plugin trust or install",
	"rta kv get":              "reveals a value, which the secret rule and rta's gates hold",
	"rta kv env":              "reveals values, which the secret rule and rta's gates hold",
	"rta kv exec":             "gives a program values, which the secret rule holds; what it runs is told of as itself",
	"rta kv headers":          "reveals values, which the secret rule holds",
}

// consentAreas are the capability areas whose writes are what agents may do:
// elsewhere a capability that writes is gated by a grant, which is what the
// rule tells of.
var consentAreas = []string{"agent", "grant", "kv", "lock", "operator"}

// Every command the rta_commands rule tells of is one this rta has, and one
// that writes: a path rta no longer has is a tell that never fires, one
// misspelled is a command an agent runs in silence, and one that only shows
// is a tell about nothing.
func TestEveryRtaCommandIsARealCommand(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRoot(reg, "test")
	for _, c := range hook.RTACommands() {
		found, rest, err := root.Find(strings.Fields(c.Path))
		if err != nil || len(rest) > 0 || found.CommandPath() != "rta "+c.Path || !found.Runnable() {
			t.Errorf("rta_commands tells of `rta %s`, which is not a command of this rta", c.Path)
		} else if !commandWrites(found) {
			t.Errorf("rta_commands tells of `rta %s`, which only shows", c.Path)
		}
	}
}

// Every hand-written command that writes, and every capability that writes in
// consentAreas, is told of by rta_commands or named in decidesNothing, and
// nothing is both.
func TestEveryCommandThatWritesIsToldOfOrSaysWhyNot(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	told := map[string]bool{}
	for _, c := range hook.RTACommands() {
		told["rta "+c.Path] = true
	}
	seen := map[string]bool{}
	walkCommands(NewRoot(reg, "test"), func(c *cobra.Command) {
		path := c.CommandPath()
		words := strings.Fields(path)
		capability := c.Annotations[annotSafety] != ""
		if !c.Runnable() || !commandWrites(c) || capability && (len(words) < 2 || !slices.Contains(consentAreas, words[1])) {
			return
		}
		seen[path] = true
		_, excused := decidesNothing[path]
		switch {
		case told[path] && excused:
			t.Errorf("`%s` is told of by rta_commands and named in decidesNothing", path)
		case !told[path] && !excused:
			t.Errorf("`%s` writes: add it to rta_commands (internal/hook/rtacommands.go) if it decides what agents may do, or say why it does not in decidesNothing", path)
		}
	})
	for path := range decidesNothing {
		if !seen[path] {
			t.Errorf("decidesNothing names `%s`, which is not a command of this rta that writes", path)
		}
	}
}
