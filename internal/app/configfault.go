package app

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// configFault is what the configuration of this process did not load with, and
// whether the person has been told.
//
// It was drawn as an error as soon as the file was read, before anything was known
// of the command. So `rta sys cpu` opened on an ERROR block and then answered, and
// `rta config check` said one missing bracket three times. What a person needs of
// it depends on what the command does with it: one that needs nothing of the config
// goes on, on the defaults, and that is a warning; one that needs it is refused,
// and the refusal is where it is said.
//
// **It is never passed over.** The file may state a fence, a rule an agent's call is
// held to or where a plugin connects, and a run that did not say the file was not
// read would be taken for a run under it. Execute says it at the end of any line
// that has not, so a command missing from the lists below costs the order the two
// are read in and nothing else.
//
// **It decides nothing.** What is refused over a config that does not read is refused
// by what asks for it: an environment (resolveProfile), a grant that names one, a
// role, the server (mcp.Options.ProfilesErr), each on the error itself.
type configFault struct {
	err  *view.Error
	said bool
}

type configFaultKey struct{}

// withConfigFault is ctx for a command line run over a configuration that did not
// load, and the fault it carries; nil when it did.
func withConfigFault(ctx context.Context, unread error) (context.Context, *configFault) {
	if unread == nil {
		return ctx, nil
	}
	fault := &configFault{err: view.AsError(unread, "config.invalid")}
	return context.WithValue(ctx, configFaultKey{}, fault), fault
}

// faultOf is the fault cmd runs over, nil for none, which every method below
// takes: a command is run outside Execute by a test and by nothing else.
func faultOf(cmd *cobra.Command) *configFault {
	ctx := cmd.Context()
	if ctx == nil {
		return nil
	}
	fault, _ := ctx.Value(configFaultKey{}).(*configFault)
	return fault
}

// faultReadBy is the fault of a read cmd made for itself, which ended in err: the one
// the process started over, in the words of the later read, or one of its own where
// the file read when the process started and no longer does.
func faultReadBy(cmd *cobra.Command, err error) *configFault {
	found := view.AsError(err, "config.invalid")
	if fault := faultOf(cmd); fault != nil {
		fault.err = found
		return fault
	}
	return &configFault{err: found}
}

// is reports whether a refusal says the fault: the file's own error, or one that has
// it among its words.
func (f *configFault) is(verr *view.Error) bool {
	return f != nil && verr != nil && verr.Code == f.err.Code && strings.Contains(verr.Message, f.err.Message)
}

// told marks the fault as said, by an answer that is about the config.
func (f *configFault) told() {
	if f != nil {
		f.said = true
	}
}

// warn says that cmd goes on without the configuration, unless that is said.
func (f *configFault) warn(cmd *cobra.Command) { f.warnThat(cmd, "running on the defaults") }

// warnThat is warn for a command that has more to say than that of what it goes on
// as.
func (f *configFault) warnThat(cmd *cobra.Command, consequence string) {
	if f == nil || f.said {
		return
	}
	f.said = true
	opts := topLevelRenderOptions(cmd.Root())
	opts.NoColor = opts.NoColor || !stderrIsTerminal() || noColorOnCommandLine(os.Args[1:])
	warning := *f.err
	warning.Message = consequence + ": " + warning.Message
	w := cmd.ErrOrStderr()
	if drawWarning(w, &warning, opts) != nil {
		fmt.Fprintln(w, "rta:", onStderr(textclean.Terminal(warning.Message)))
	}
}

// before is called ahead of a refusal. One that says the fault is the one time it is
// said; any other stands under the warning, since the defaults the command ran on may
// be why.
func (f *configFault) before(cmd *cobra.Command, verr *view.Error) {
	if f.is(verr) {
		f.told()
		return
	}
	f.warn(cmd)
}

// aboutConfig are the commands that show, check, change or switch what the config
// states: over a file that does not read they are refused for it, or say it in
// their answer. The hooks are written for the rules it turns on, and the rest of
// `rta hook` reads what is on disk.
var aboutConfig = []string{"config", "dashboard", "profile", "use", "login", "logout", "doctor", "hook install", "hook rules"}

// goesOnOverFault is whether cmd is known before it runs to need nothing of the
// configuration, so that the warning can stand above whatever it writes: a command of
// rta's own that is not about the config. A capability is not known to, since it may
// be called through an environment (runCapability), and the server has more to say than
// the warning does. A group prints help or refuses its arguments.
func goesOnOverFault(cmd *cobra.Command) bool {
	if cmd.HasSubCommands() || cmd.Annotations[annotSafety] != "" {
		return false
	}
	words := strings.Fields(cmd.CommandPath())[1:]
	under := func(command string) bool {
		named := strings.Fields(command)
		return len(words) >= len(named) && slices.Equal(words[:len(named)], named)
	}
	return len(words) > 0 && !slices.ContainsFunc(aboutConfig, under) && !slices.Equal(words, []string{"mcp", "serve"})
}

// readsConfigItself is whether the handlers of a namespace read the environments and
// the roles for themselves and may refuse over a config that does not read, as the
// consent commands do. Only the answer says which it was, so the warning waits for it.
func readsConfigItself(namespace string) bool { return namespace == "grant" }
