// Package notify rings the doorbell on this machine's desktop, so a call
// parked for a person's answer is something they find out about rather than
// something they have to go looking for (the "what is not built here"
// list, now built).
//
// A shell-out to whatever notifier the desktop already has, in the same
// doctrine as git, ssh, kubectl and internal/clipboard: rta does not carry a
// DBus client or a Cocoa binding to say four words.
//
// **Text is never interpolated into a script.** AppleScript is a language,
// `display notification "…"` is a string literal in it, and a body assembled
// by concatenation is one quotation mark away from being code — on a machine
// whose whole reason for running rta is that something else on it is not
// trusted. So the AppleScript here is a constant that reads its arguments
// out of `argv`, and the text arrives as argv, past `--`. The property is
// held here rather than at each call site, because a caller who has to
// remember it is a caller who will one day forget.
//
// **It rings, where the desktop can.** On macOS a notification is a banner in
// one corner for five seconds, and somebody who looks at another window sees
// nothing of it. The sound is the system's own, under the volume and the
// Focus the person set. A notification service on Linux decides on its sounds
// itself.
//
// **A click is the notifier's, not rta's.** macOS opens the program that sent a
// notification when somebody clicks it, and for osascript that is Script Editor
// with a dialog to open a file: a dead end, in front of what the person was doing.
// So terminal-notifier goes first where it is installed and allowed, since it can
// be told which application to bring back, and it is told the one rta was started
// from.
//
// **Who may ask a person for that permission is `rta mcp ring`, and no server.**
// macOS asks when a program sends its first notification, the program waits for
// the answer, and a program that ends before it takes the question off the screen
// and leaves a no behind, for good. A bell has seconds and rings when nobody may be
// there. So it looks first whether terminal-notifier is allowed (Permission) and
// goes by osascript until then, and the command somebody typed is what asks (Ask).
//
// It is best-effort by construction. Every failure — no notifier installed,
// a headless box, macOS declining to show it, a notification daemon that
// never answers — is a notification the operator does not get, never a call
// that does not run.
package notify

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// timeout bounds the shell-out.
//
// notify-send talks to the desktop over DBus and blocks on the default DBus
// reply timeout — twenty-five seconds — when nothing is listening, which is
// the normal state of a server reached over SSH. Nobody waits for it, so this
// is no more than how long a process with nothing to say is left standing, and
// it has to be longer than a notifier takes to start on a machine that is busy:
// three seconds were not, and what was given up on was the bell of a desktop
// that would have rung.
const timeout = 10 * time.Second

// maxLen caps each field, in runes. A notification is a line and a half of
// somebody's screen; past this the desktop truncates it in its own way, and
// what gets cut is unpredictable.
const maxLen = 200

// ErrNoNotifier means this machine has nothing to show a notification with.
var ErrNoNotifier = errors.New("no desktop notifier on this machine")

// Note is one notification.
type Note struct {
	// Title and Body are plain text. Neither may carry markup, control
	// characters or newlines by the time they reach a notifier — clean does
	// that, and it is not the caller's job.
	Title string
	Body  string
	// TTL, when set, asks the desktop to take the notification away by
	// itself. A doorbell for a call that stopped waiting ten minutes ago is
	// a lie on somebody's screen. Honoured on Linux; on macOS whoever sent it
	// takes it away (Withdraw).
	TTL time.Duration
	// Group, when set, is the name to withdraw the note by, and a note takes the
	// place of the one before it that has the same. It is shown to nobody.
	Group string
}

// Available reports whether a notifier is installed, without sending
// anything, so a caller can say "you asked for notifications and there are
// none here" once at startup rather than failing silently at each call.
func Available() bool {
	return slices.ContainsFunc(programs(runtime.GOOS), func(p program) bool {
		_, err := exec.LookPath(p.name)
		return err == nil
	})
}

// Send shows the note and names the program that took it, or says why none did.
//
// The next program is tried when one fails or is not allowed, so that the one that
// comes with the system rings where the first cannot.
func Send(ctx context.Context, n Note) (string, error) {
	n, err := n.cleaned()
	if err != nil {
		return "", err
	}
	err = ErrNoNotifier
	for _, p := range programs(runtime.GOOS) {
		path, missing := exec.LookPath(p.name)
		if missing != nil {
			continue
		}
		if p.name == TerminalNotifier && permission(ctx, path) != Allowed {
			err = errNotAllowed
			continue
		}
		if err = run(ctx, path, p.argv(n)); err == nil {
			return p.name, nil
		}
	}
	return "", err
}

var errNotAllowed = errors.New("macOS does not let " + TerminalNotifier + " show notifications")

// cleaned is n as a notifier may have it.
//
// Every way out of this package goes through it rather than taking a note cleaned.
// The promise is that a notifier only ever receives one line of printable text, and
// a promise kept by whoever remembers to call a helper first is a promise with a
// hole in it the day somebody adds a second caller.
func (n Note) cleaned() (Note, error) {
	n.Title, n.Body, n.Group = clean(n.Title), clean(n.Body), clean(n.Group)
	if n.Title == "" {
		return n, errors.New("a notification with no title is a blank box")
	}
	return n, nil
}

// Withdraw takes the note of that group off the screen and out of Notification Centre.
//
// A person can have terminal-notifier's notifications stay until they close them, which
// is what a call that waits longer than a banner stands asks for, and each call that was
// answered then left one that said an agent was waiting. Nothing takes one of osascript's
// back, and those go by themselves unless Script Editor's are set to stay.
func Withdraw(ctx context.Context, group string) {
	path, err := exec.LookPath(TerminalNotifier)
	if runtime.GOOS != "darwin" || err != nil || permission(ctx, path) != Allowed {
		return
	}
	_ = run(ctx, path, []string{"-remove", `\` + clean(group)})
}

// Ring shows n for as long as ctx lasts, for a note about something that is over once ctx
// is, and returns when nothing is left to take away, or with why it was not shown.
//
// The end of ctx ends a notifier that has not answered yet, and takes away a note that stays
// on the screen until somebody closes it, by n's Group.
func Ring(ctx context.Context, n Note) error {
	by, err := Send(ctx, n)
	// One that was ended at its work may have shown it already.
	cutShort := err != nil && ctx.Err() != nil
	if err != nil && !cutShort {
		return err
	}
	if by == TerminalNotifier || cutShort {
		<-ctx.Done()
		Withdraw(context.WithoutCancel(ctx), n.Group)
	}
	return nil
}

// Permission is what macOS says of terminal-notifier, in the words the program
// reports it in, and "" where it is not installed or does not say.
type Permission string

const (
	Allowed Permission = "authorized"
	Refused Permission = "denied"
	Unasked Permission = "not requested yet"
)

// Clickable is the permission of terminal-notifier on this machine.
func Clickable(ctx context.Context) Permission {
	path, err := exec.LookPath(TerminalNotifier)
	if runtime.GOOS != "darwin" || err != nil {
		return ""
	}
	return permission(ctx, path)
}

// permission reads the one line of the report that says it. `-list` with the name of
// no notification stands beside `-diagnose` for a version from before that option,
// which would send an empty notification for want of anything it knows.
func permission(ctx context.Context, path string) Permission {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// It exits with a failure for everything but Allowed, having said which.
	report, _ := exec.CommandContext(ctx, path, "-diagnose", "-list", "none").Output()
	for line := range strings.Lines(string(report)) {
		if said, ok := strings.CutPrefix(strings.TrimSpace(line), "authorization "); ok {
			return Permission(strings.TrimSpace(said))
		}
	}
	return ""
}

// Ask sends n through terminal-notifier, which makes macOS ask whether it may send any,
// and waits for the person to answer: whether n was shown, and false after wait or once
// ctx is done.
//
// **The program is left running then, and out of the reach of a ctrl+c.** The question
// goes with it, and macOS keeps one that vanished as a refusal and never asks again. Left
// alone it ends by itself, with the answer.
func Ask(ctx context.Context, n Note, wait time.Duration) bool {
	n, err := n.cleaned()
	if err != nil {
		return false
	}
	path, err := exec.LookPath(TerminalNotifier)
	if err != nil {
		return false
	}
	cmd := exec.CommandContext(context.WithoutCancel(ctx), path, terminalNotifierArgs(n)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return false
	}
	answered := make(chan error, 1)
	go func() { answered <- cmd.Wait() }()
	select {
	case err := <-answered:
		return err == nil
	case <-ctx.Done():
	case <-time.After(wait):
	}
	return false
}

func run(ctx context.Context, name string, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// No stdin, and its output goes nowhere: under `rta mcp serve` stdout is
	// the agent's JSON-RPC channel, and a notifier that decides to print a
	// deprecation warning must not be able to write into it.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("the desktop did not answer")
		}
		return err
	}
	return nil
}

// The programs a note is handed to, by the name they are looked up under.
const (
	TerminalNotifier = "terminal-notifier"
	Osascript        = "osascript"
	NotifySend       = "notify-send"
)

// program is a notifier and its command line for a cleaned note, with the text
// always in argument position.
type program struct {
	name string
	argv func(Note) []string
}

// programs lists the notifiers of a platform, the one to prefer first.
func programs(goos string) []program {
	if goos == "darwin" {
		return []program{{TerminalNotifier, terminalNotifierArgs}, {Osascript, osascriptArgs}}
	}
	return []program{{NotifySend, notifySendArgs}}
}

// osascriptArgs is a constant script. `on run argv` is how an osascript
// invocation reads its arguments, and `--` stops the two that follow from being
// read as options should a title ever begin with a dash.
func osascriptArgs(n Note) []string {
	return []string{
		"-e", "on run argv",
		"-e", "display notification (item 1 of argv) with title (item 2 of argv) sound name \"Glass\"",
		"-e", "end run",
		"--", n.Body, n.Title,
	}
}

// terminalNotifierArgs starts every value with a backslash, which the program
// takes off again.
//
// It reads its options through NSUserDefaults, which parses a value as a
// property list first: one that begins with `[` or a quote is lost, and one that
// begins with a dash is taken for the next option, of which `-execute` runs a
// command in a shell on a click. Behind a backslash each is a plain string.
func terminalNotifierArgs(n Note) []string {
	args := []string{"-title", `\` + n.Title, "-message", `\` + n.Body, "-sound", "Glass"}
	if app := StartedFrom(); app != "" {
		args = append(args, "-activate", `\`+app)
	}
	if n.Group != "" {
		args = append(args, "-group", `\`+n.Group)
	}
	return args
}

func notifySendArgs(n Note) []string {
	args := []string{"--app-name=rta", "--urgency=normal"}
	if n.TTL > 0 {
		args = append(args, "--expire-time="+durationMillis(n.TTL))
	}
	// notify-send takes the summary and the body as positional arguments;
	// `--` keeps them positional whatever they start with.
	return append(args, "--", n.Title, n.Body)
}

// bundleID is the form Apple gives an application's identifier.
var bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

// StartedFrom is the macOS application this process was started from, by its
// bundle identifier, and nothing where that is not known.
//
// macOS sets the variable for every application it launches and each child
// inherits it, through a shell, a multiplexer or an agent's client: it names the
// terminal or the editor the person was in, which is where the answer is typed.
func StartedFrom() string {
	if app := os.Getenv("__CFBundleIdentifier"); len(app) <= maxLen && bundleID.MatchString(app) {
		return app
	}
	return ""
}

func durationMillis(d time.Duration) string {
	ms := d.Milliseconds()
	if ms < 1000 {
		ms = 1000
	}
	// A day of milliseconds is past what any notification daemon honours,
	// and past what anybody means by "still relevant".
	if ms > 86_400_000 {
		ms = 86_400_000
	}
	return strconv.FormatInt(ms, 10)
}

// clean is the floor under every caller: one line of printable text, capped.
//
// Newlines and control characters go because a notification is one field on
// somebody's screen and a terminal is not the only thing that renders
// escape sequences. `<` goes because notify-send's body is parsed for a
// small set of HTML-ish tags on most desktops, and text that arrives as
// markup is text that displays as something other than what was written —
// the same reason declared text is refused an escape sequence in
// pkg/plugin/text.go, one channel along.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxLen {
			b.WriteString("…")
			break
		}
		switch {
		case r == '<':
			b.WriteRune('(')
		case r == '>':
			b.WriteRune(')')
		case r == '&':
			b.WriteString("and")
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r) || !unicode.IsGraphic(r):
			continue
		default:
			b.WriteRune(r)
		}
		n++
	}
	return strings.TrimSpace(b.String())
}
