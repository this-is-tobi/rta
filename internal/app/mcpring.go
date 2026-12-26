package app

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newMCPRingCommand is `rta mcp ring`: one notification, sent as a parked call sends its own.
//
// **Nothing else says whether one shows.** A notifier answers that it handed the
// notification on, and what becomes of it is the desktop's: macOS shows it under the name of
// another program, which nobody remembers to have allowed, and a Focus keeps every one back.
// So the way to find out was a call that ran out while the person sat in front of the screen.
//
// It says that it is a test. A person who has a server running reads the other text as an
// agent that waits.
//
// It is also where macOS asks whether terminal-notifier may send any (notify.Ask), since
// somebody is there to answer who has just typed this.
func newMCPRingCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "ring",
		Short: "Ring this desktop once, to see that a waiting call would show",
		Long: "Sends one desktop notification, the way a server started with --consent-notify does when a call waits " +
			"for your answer. rta can only hand it to the desktop, so whether it shows is for you to see: the answer " +
			"says where to look when it does not.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !notify.Available() {
				return view.Errorf("mcp.ring.none", "there is no desktop notifier on this machine").
					WithHint("on Linux it is notify-send, of libnotify; without one a parked call shows in `rta agent pending` and in the TUI")
			}
			if opts.dryRun {
				return renderView(cmd, opts, view.Text{Body: "would ring this desktop once"})
			}
			ctx := cmd.Context()
			note := notify.Note{Title: "rta — this is a test", Body: "a call that waits for your answer rings like this", Group: "rta-ring"}
			by, clickable := "", notify.Clickable(ctx)
			if clickable == notify.Unasked {
				fmt.Fprintln(cmd.ErrOrStderr(), "macOS asks at the top right of the screen whether terminal-notifier may send notifications: allow it there")
				if notify.Ask(ctx, note, answerWithin) {
					by = notify.TerminalNotifier
				}
				clickable = notify.Clickable(ctx)
			}
			if by == "" {
				var err error
				if by, err = notify.Send(ctx, note); err != nil {
					return view.Errorf("mcp.ring.failed", "this desktop took no notification: %v", err).
						WithHint("a session over SSH has no desktop to ring; there, `rta agent pending` lists what waits")
				}
			}
			pairs := append([]view.Pair{{Key: "rang", Value: "this desktop, once, through " + by}}, aboutNotificationsOf(by, notify.StartedFrom(), clickable)...)
			return renderView(cmd, opts, view.KeyValue{Pairs: append(pairs,
				view.Pair{Key: "who rings", Value: "a server registered with --consent-notify, for each call that waits for you (`rta mcp install <client> --consent-notify`)"},
			)})
		},
	}
}

// answerWithin is how long this waits for the person to answer macOS, a var so that a test
// need not.
var answerWithin = 90 * time.Second

// aboutNotificationsOf is what a person cannot see from a notification that the program by
// sent: where to look when none showed, and what a click on it does. app is the application
// this was started from, when macOS says, and clickable is whether terminal-notifier may send.
//
// macOS lists an application under the name it has in the person's language, so the English
// one alone sends most people looking for something that is not in the list.
func aboutNotificationsOf(by, app string, clickable notify.Permission) []view.Pair {
	const none, click, stays = "if none showed", "a click on it", "how long it stays"
	const heldBack = "allow it in System Settings > Notifications. A Focus holds it back, and so does a shared or mirrored screen"
	switch by {
	case notify.TerminalNotifier:
		opens := "nothing, since macOS does not say which app this was started from"
		if app != "" {
			opens = "brings back " + app + ", the app this was started from. A server's brings back the app of the server"
		}
		return []view.Pair{
			{Key: none, Value: "macOS shows it as terminal-notifier's: " + heldBack},
			{Key: click, Value: opens},
			{Key: stays, Value: "a few seconds. With the alert style Persistent, in System Settings > Notifications > terminal-notifier, the one of a waiting call stays until that waits no longer"},
		}
	case notify.Osascript:
		instead := "With terminal-notifier installed (`brew install terminal-notifier`), a click brings back the app the server was started from"
		switch clickable {
		case notify.Refused:
			instead = "terminal-notifier is installed and macOS does not let it: allow terminal-notifier in System Settings > Notifications, and a click brings back the app the server was started from"
		case notify.Unasked:
			instead = "macOS still asks whether terminal-notifier may send notifications: allow it, and a click brings back the app the server was started from"
		}
		return []view.Pair{
			{Key: none, Value: "macOS shows it as Script Editor's, the app behind osascript, by the name it has in your language: " + heldBack},
			{Key: click, Value: "opens Script Editor, where there is nothing to do: the answer goes in a terminal, with `rta agent approve` or in the TUI. " + instead},
		}
	}
	return []view.Pair{{Key: none, Value: "the notification service of this desktop took it: its settings, or a do not disturb, hold it back"}}
}
