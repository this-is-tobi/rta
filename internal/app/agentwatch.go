package app

import (
	"cmp"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/agent"
	"github.com/this-is-tobi/rta/internal/notify"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// watchFor is how long `rta agent watch` stays open when nobody says, and watchMost the most
// anybody can ask for: a working day. The operator key is unlocked for that long, in a
// terminal somebody may have walked away from.
const (
	watchFor  = time.Hour
	watchMost = 8 * time.Hour
)

// attachWatchCommand adds `rta agent watch` to the agent commands.
//
// A command and not a capability, so that it is never a tool over MCP and never a form: it
// puts questions to a person for as long as it runs, and answers with their key.
func attachWatchCommand(group *cobra.Command, opts *globalOpts) {
	if group != nil {
		group.AddCommand(newAgentWatchCommand(opts))
	}
}

func newAgentWatchCommand(opts *globalOpts) *cobra.Command {
	var (
		server string
		window time.Duration
		ring   bool
	)
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Stay open and answer the calls that wait on a remote server, under one passphrase",
		Long: "Asks for your operator key's passphrase once and stays open. Each call that waits on the server is shown as " +
			"`rta agent approve` shows it, one at a time, and you answer it with a key: y approves this one call, n denies " +
			"it, s shows the whole of it, and Enter leaves it waiting. The terminal beeps when a call comes in.\n\n" +
			"The key stays unlocked in this command alone, and goes with it: when you press ctrl+c, or by itself once --for " +
			"is over. Until then whoever can type in this terminal can answer for you, so close it when you leave.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case server == "":
				return serveUsage("rta agent watch needs --server, the server whose calls you answer",
					"it is a name from "+cmp.Or(operatorid.RemotesPath(), "the remotes.yaml beside your config file")+". The calls that wait on this machine are answered in the TUI, or with `rta agent approve`")
			case window <= 0 || window > watchMost:
				return serveUsage("--for is how long the watch stays open, up to "+format.Duration(watchMost),
					"the operator key is unlocked for that long; start it again when it has closed")
			case opts.yes:
				return serveUsage("--yes does not combine with rta agent watch", "each call is shown to you and answered by itself")
			}
			if _, verr := operatorid.ServerURL(server); verr != nil {
				return verr
			}
			if opts.dryRun {
				return renderView(cmd, opts, view.Text{Body: "would ask for the operator key's passphrase, then put to you each call that waits on " +
					server + ", for " + format.Duration(window)})
			}
			if ring && !notify.Available() {
				return view.Errorf("agent.watch.notify", "there is no desktop notifier on this machine").
					WithHint("on Linux it is notify-send, of libnotify; without --notify the terminal beeps for each call")
			}
			if !confirmTerminal() {
				return view.Errorf("agent.watch.terminal", "there is nobody to ask: rta agent watch puts each call to a person at a terminal").
					WithHint("`" + plugin.SurfaceCLI.Call("agent.pending", plugin.Arg{Name: "server", Value: server}) + "` at a terminal lists what waits")
			}
			receipt, verr := agent.Watch{Server: server, For: window, Notify: ring, Show: func(v view.View) {
				_ = cli.Render(cmd.ErrOrStderr(), v, questionOptions(cmd, opts.noColor))
			}}.Run(cmd.Context())
			if verr != nil {
				return verr
			}
			return renderView(cmd, opts, receipt)
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "the server whose waiting calls you answer (a name from remotes.yaml)")
	cmd.Flags().Var(durationInto(&window, watchFor), "for", "how long it stays open before it closes by itself, up to "+format.Duration(watchMost))
	cmd.Flags().BoolVar(&ring, "notify", false, "also send a desktop notification when a call comes in")
	completeFlag(cmd, "server", func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return operatorid.ServerNames(), cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}
