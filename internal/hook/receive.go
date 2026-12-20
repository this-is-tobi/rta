package hook

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
)

// MaxPayload is how much of a payload the receiver reads. Every field rta keeps
// comes before a tool's output in the payloads the CLIs send, except the call
// id Claude Code puts after it, which the end of a longer one still carries
// (tailSize).
const MaxPayload = 4 << 20

// tailSize is how much of the end of a payload longer than MaxPayload is kept.
const tailSize = 64 << 10

// deadline is how long the receiver may take. Copilot CLI waits for its hooks,
// and a hook that hangs on a full disk or a stalled network home must not hold
// an agent's turn: past it the receiver answers as if it had recorded.
//
// A second, under the 1.5 seconds Claude Code gives the hooks of a session's
// end in all, which a timeout in a plugin's hooks file cannot raise: a receiver
// still running then is cancelled rather than answered, on exactly the slow
// disk this deadline is for. A record takes a few milliseconds.
const deadline = time.Second

// IsReceiver says whether a command line is a CLI running the receiver: `rta
// hook <cli> …` for an entry rta puts hooks into. cmd/rta asks before anything
// else, so the receiver costs a process start and no more. Every other `rta
// hook` line — install, uninstall, status — is the command tree's.
func IsReceiver(args []string) bool {
	if len(args) < 2 || args[0] != "hook" {
		return false
	}
	c, ok := Find(args[1])
	return ok && c.Install != nil
}

// request is the receiver's command line: `<cli> <event> [--data <dir>]
// [--no-prompt-titles]`, the shape rta writes into a hook.
type request struct {
	cli, event string
	data       string
	titles     bool
}

// parseRequest reads the arguments after `rta hook`. A word it does not know
// is skipped: the hook file may be one a later rta wrote, and an event
// recorded without that flag's effect beats an event lost. The CLI and the
// event come first, where rta writes them, so a later flag's value is never
// taken for either.
func parseRequest(args []string) request {
	r := request{titles: true}
	if len(args) > 0 {
		r.cli = args[0]
	}
	if len(args) > 1 {
		r.event = args[1]
	}
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--data":
			if i+1 < len(args) {
				r.data = args[i+1]
				i++
			}
		case "--no-prompt-titles":
			r.titles = false
		}
	}
	return r
}

// Receive is what a CLI runs on one of its events: it reads the payload from
// stdin, records what the CLI's entry keeps of it, and prints the entry's
// Reply and nothing else. It answers 0 whatever happens — an unknown CLI or
// event, a payload that is not JSON, a record it cannot write, a deadline
// passed, a panic of its own — because some CLIs read any other exit as a
// verdict on the call, and a hook rta installed must never be one.
func Receive(args []string, stdin io.Reader, stdout io.Writer) int {
	return receiveWithin(deadline, args, stdin, stdout)
}

func receiveWithin(deadline time.Duration, args []string, stdin io.Reader, stdout io.Writer) (code int) {
	defer func() { _ = recover() }()
	r := parseRequest(args)
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		// Standard error, so that standard output carries the Reply alone even
		// in a case nobody foresaw.
		fmt.Fprintln(os.Stderr, "rta hook is run by an AI CLI on each of its events, "+
			"with the event on its standard input: at a terminal it has nothing to read. "+
			"`rta hook install` puts it into the CLIs found here.")
		return 0
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		record(r, stdin, time.Now())
	}()
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
	if c, ok := Find(r.cli); ok && c.Reply != "" {
		_, _ = io.WriteString(stdout, c.Reply)
	}
	return 0
}

// record reads the whole payload, whatever it is for, and records the event
// it carries. Reading comes first: a hook that exits with its input unread
// leaves the CLI writing into a closed pipe, which it may report as the
// hook's failure.
func record(r request, stdin io.Reader, now time.Time) {
	payload, cut := readPayload(stdin)
	c, ok := Find(r.cli)
	if !ok {
		return
	}
	home, _ := os.UserHomeDir()
	e, ok := Normalize(c, r.event, payload, Options{Now: now, Home: home, Titles: r.titles, Cut: cut})
	if !ok {
		return
	}
	dir, ok := dataDir(r.data)
	if !ok {
		return
	}
	if e.Event == activity.EventSessionStart {
		prune(dir, now)
	}
	_ = activity.Append(dir, e)
}

// readPayload reads stdin to its end: the first MaxPayload bytes, and of the
// rest only its last tailSize, which it reports as cut.
func readPayload(stdin io.Reader) (payload []byte, cut bool) {
	if stdin == nil {
		return nil, false
	}
	head, err := io.ReadAll(io.LimitReader(stdin, MaxPayload))
	if err != nil || len(head) < MaxPayload {
		return head, false
	}
	tail := lastOf(stdin, tailSize)
	if len(tail) == 0 {
		return head, false
	}
	return append(head, tail...), true
}

// lastOf reads r to its end and answers its last n bytes.
func lastOf(r io.Reader, n int) []byte {
	kept := make([]byte, 0, 2*n)
	chunk := make([]byte, 32<<10)
	for {
		k, err := r.Read(chunk)
		kept = append(kept, chunk[:k]...)
		if len(kept) > n {
			kept = append(kept[:0], kept[len(kept)-n:]...)
		}
		if err != nil {
			return kept
		}
	}
}

// dataDir is where the record goes: the directory the hook names, which `rta
// hook install` writes so that a CLI started with another environment than
// the person's shell still records where rta reads, else rta's own. A
// relative one is not honoured: it would be resolved against the directory
// the agent works in, and put the record inside the project it is working on.
func dataDir(named string) (string, bool) {
	if named != "" && filepath.IsAbs(named) {
		return named, true
	}
	dir, err := paths.EnsureData()
	return dir, err == nil
}

// Retention is how much of the record cfg keeps: what the hooks: block of a
// file somebody named says, and the record's defaults for what it leaves out.
func Retention(cfg config.Config) activity.Retention {
	r := activity.DefaultRetention()
	keep, maxBytes := cfg.TrustedHooks().Retention()
	if keep > 0 {
		r.Keep = keep
	}
	if maxBytes > 0 {
		r.MaxBytes = maxBytes
	}
	return r
}

// prune holds the record to what the config file keeps. It runs on a session
// start, the one event a person waits on least, and reads the config file
// there and nowhere else: a tool call costs a process start and one write.
//
// A config file that does not read prunes nothing. It says nothing of what the
// person keeps, a typo elsewhere in it would otherwise cut a year's record to
// the default month, and a day deleted on a guess is not undone.
func prune(dataDir string, now time.Time) {
	cfg, err := config.Load()
	if err != nil {
		return
	}
	_ = activity.Prune(dataDir, Retention(cfg), now)
}
