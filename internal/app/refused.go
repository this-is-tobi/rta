package app

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/view"
)

// attachRefused gives a capability rta refuses to run the command it would have
// had, which says why.
//
// It is in no list a command is made from (registry.Refused), so without this
// the command was one rta had never heard of: whoever followed the plugin's own
// README was told "unknown command", which reads as a plugin that was not
// installed or a word mistyped, and neither is what stands in the way.
//
// **Whatever is typed after it is taken and not read.** The inputs of the
// capability may be what this rta does not know, so a flag it cannot place is
// not a mistake of the caller's, and refusing the flag would put that in front
// of the one reason nothing they type will work. rta's own flags still apply,
// so --help and -o do what they do everywhere.
//
// Attached after the capabilities, onto the command a runnable one of the same
// words has already made where there is one: demo.thing is refused while
// demo.thing.show runs, and `rta demo thing show` still has to.
func attachRefused(parent *cobra.Command, f registry.Refused) {
	cmd := parent
	for _, word := range f.Capability.Words()[1:] {
		cmd = findOrCreate(cmd, word)
	}
	cmd.Short = "refused, needs a newer rta: " + f.Capability.Summary
	cmd.Long = f.Capability.Summary + "\n\nThis rta does not run it: " + f.Why() + ". " +
		strings.ToUpper(registry.UpgradeHint[:1]) + registry.UpgradeHint[1:] + "."
	cmd.Args = cobra.ArbitraryArgs
	cmd.FParseErrWhitelist.UnknownFlags = true
	cmd.ValidArgsFunction = cobra.NoFileCompletions
	cmd.RunE = func(*cobra.Command, []string) error { return f.Refusal() }
}

// refusedWarnings are what a list of capabilities says it leaves out: each one
// rta refuses to run, with the reason and the way out.
func refusedWarnings(refused []registry.Refused) []view.Error {
	out := make([]view.Error, 0, len(refused))
	for _, f := range refused {
		out = append(out, *f.Refusal())
	}
	return out
}

// refusedPairs are the rows a receipt gives them: whoever put the plugin here is
// reading it now, and would otherwise meet the refusal as the first call's.
func refusedPairs(refused []registry.Refused) []view.Pair {
	out := make([]view.Pair, 0, len(refused))
	for _, f := range refused {
		out = append(out, view.Pair{Key: "refused",
			Value: f.Capability.ID + " — " + f.Why() + "; " + registry.UpgradeHint})
	}
	return out
}
