package hook

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/aicli"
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

// judgeShare is the part of what is left of the deadline that judging a call may
// take, one in so many: the rest is for writing the event down, and for the
// rules' answer.
const judgeShare = 2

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
// [--no-prompt-titles] [--rules]`, the shape rta writes into a hook. --rules
// is written when a rule is on (`rta hook rules`): only such a hook answers
// before a call, and one without it is phase one's, which records alone.
// The status line is `<cli> statusline [--data <dir>] [--also <command>]`,
// --also the person's own status line command (statusline.go).
type request struct {
	cli, event string
	data       string
	titles     bool
	rules      bool
	also       string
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
		case "--rules":
			r.rules = true
		case "--also":
			if i+1 < len(args) {
				r.also = args[i+1]
				i++
			}
		}
	}
	return r
}

// Receive is what a CLI runs on one of its events: it reads the payload from
// stdin, records what the CLI's entry keeps of it, and prints the entry's
// Reply and nothing else — or, before a call a rule fires on, the rule's
// answer in the CLI's shape (answer.go). It answers 0 whatever happens — an
// unknown CLI or event, a payload that is not JSON, a record it cannot write,
// a deadline passed, a panic of its own — because some CLIs read any other
// exit as a verdict on the call, and a hook rta installed must never be one.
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
	if r.event == statusLineEvent {
		// The CLI cancels a run of its status line that the next one
		// overtakes: the person's command, in a process group of its own,
		// would outlive rta unless rta kills it on the way out.
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
		defer stop()
		return statusLineWithin(ctx, statusLineDeadline, r, stdin, stdout, os.Getenv, time.Now())
	}
	done := make(chan struct{})
	start := time.Now()
	v := &verdict{}
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		record(r, stdin, start, start.Add(deadline), v)
	}()
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
	reply, answered := v.giveUp()
	if !answered {
		if c, ok := Find(r.cli); ok {
			reply = c.Reply
		}
	}
	if reply != "" {
		_, _ = io.WriteString(stdout, reply)
	}
	if answered {
		// The answer is printed; what is left is writing it down, which a
		// process that exits now would cut. Cut short, the ask is not kept, and
		// the next send asks again.
		select {
		case <-done:
		case <-time.After(keepGrace):
		}
	}
	return 0
}

// keepGrace is how long an answer printed at the deadline waits for its own
// record and state to be written.
const keepGrace = 250 * time.Millisecond

// record reads the whole payload, whatever it is for, and records the event
// it carries. Reading comes first: a hook that exits with its input unread
// leaves the CLI writing into a closed pipe, which it may report as the
// hook's failure.
//
// With --rules it then answers a pre-call (answerCall) or takes a result into
// the session's state (observeResult), in time for until.
func record(r request, stdin io.Reader, now, until time.Time, v *verdict) {
	payload, head := readPayload(stdin)
	c, ok := Find(r.cli)
	if !ok {
		return
	}
	precall := r.rules && c.Asks != nil && r.event == c.Asks.Event
	if precall {
		c = withCallRule(c)
	}
	home, _ := os.UserHomeDir()
	e, sent, ok := Normalize(c, r.event, payload, Options{Now: now, Home: home, Titles: r.titles, Head: head})
	if !ok {
		return
	}
	made := call{kind: e.Kind, subject: e.Subject, sent: sent}
	if sent.kind != "" {
		made.place = PlaceOf(e.Cwd, home)
		made.judgement = judgeIn(time.Until(until)/judgeShare, func(found func(judgement)) judgement { return sent.judging(made.place, found) })
		e.Touched = made.touched()
	}
	dir, ok := dataDir(r.data)
	if !ok {
		return
	}
	if e.Event == activity.EventSessionStart {
		prune(dir, now)
	}
	if !precall || c.Asks.Records {
		_ = activity.Append(dir, e)
	}
	switch {
	case precall:
		answerCall(c, dir, e, made, home, until, v)
	case r.rules && c.Asks != nil && e.Event == activity.EventResult:
		observeResult(dir, e, home, until)
	}
}

// withCallRule is c with its pre-call event read as a call, for a CLI whose
// recorded events leave it out (Copilot CLI, whose hooks name it only when a
// rule is on).
func withCallRule(c CLI) CLI {
	if _, ok := c.Event(c.Asks.Event); ok {
		return c
	}
	c.Events = append(slices.Clone(c.Events), aicli.Event{Name: c.Asks.Event, As: activity.EventCall})
	return c
}

// answerCall is the rules' answer before the call e, which made is as it was
// sent and judged, kept in the record and the session's state only once the
// verdict says it will be printed.
func answerCall(c CLI, dir string, e activity.Event, made call, home string, until time.Time, v *verdict) {
	_ = updateState(dir, e.CLI, e.Session, time.Until(until), func(s *State, found bool) error {
		if !found {
			rebuildState(s, dir, e.CLI, e.Session, home, e.At)
		}
		readRules(s)
		made.offers = offered(c, s, made.place)
		a := decide(s, made)
		if len(a.Says) == 0 {
			return nil
		}
		if !c.Asks.CanAsk {
			a = a.told()
		}
		a.ChecksOff = slices.Contains(c.ModesOff, e.Mode)
		if !v.answer(c.Encode(a)) {
			return errAbandoned
		}
		// One event per rule, so that the record says which rule said what. That
		// a call was read in part is no rule's word, and its event says it; that
		// the rules were not read is no word on the call.
		for _, said := range a.Says {
			if said.once != "" {
				s.give(said.once, e.At)
			}
			if said.Rule == "" {
				continue
			}
			_ = activity.Append(dir, activity.Event{V: e.V, At: e.At, CLI: e.CLI, Via: e.Via, Session: e.Session,
				Event: said.Kind, Tool: e.Tool, Kind: e.Kind, Subject: e.Subject, Touched: e.Touched, Call: e.Call,
				Cwd: e.Cwd, Agent: e.Agent, Reason: said.Rule, Said: said.Text})
			if said.Kind == AnswerAsk {
				if s.Asked == nil {
					s.Asked = map[string]Leg{}
				}
				s.Asked[askKey(e)] = Leg{Kind: e.Kind, Subject: e.Subject, At: e.At}
			}
		}
		return nil
	})
}

// offered is whether the rta servers c starts for the session s, in place,
// offer a program's tools, for the nudge: nil where c shows the agent nothing
// a hook says, or rta does not read where c registers its servers.
func offered(c CLI, s *State, place Place) func(nudged) bool {
	if c.Asks == nil || !c.Asks.CanTell || c.Servers == nil {
		return nil
	}
	env := HostEnv()
	return func(n nudged) bool {
		return (n.Builtin || PluginInstalled(env, n.Area)) && s.serves(c, env, place.sessionDirs(), n.Area)
	}
}

// observeResult takes the result e, already recorded, into its session's
// state. A state that is not there is rebuilt from the record, which holds e.
func observeResult(dir string, e activity.Event, home string, until time.Time) {
	_ = updateState(dir, e.CLI, e.Session, time.Until(until), func(s *State, found bool) error {
		if !found {
			rebuildState(s, dir, e.CLI, e.Session, home, e.At)
			return nil
		}
		revealed := false
		if CallsRTA(e.Kind, e.Subject) {
			rows, _ := agentlog.RevealedBetween(e.At.Add(-revealLead), e.At.Add(revealLag))
			revealed = revealFor(rows, map[int]bool{}, mcpTool(e.Subject), e.At)
		}
		s.Observe(e, JudgeCall(e.Kind, e.Subject, e.Touched, PlaceOf(e.Cwd, home), CallsRTA(e.Kind, e.Subject), revealed))
		return nil
	})
}

// rebuildState is a session's state drawn from its record, for a session
// whose state was never written — the rule turned on in the middle of it — or
// was pruned. rta's reveals are read from its record once, for the span of
// the session's calls to it.
func rebuildState(s *State, dir, cli, session, home string, now time.Time) {
	events, _, _ := activity.ReadSession(dir, session, now.Add(-activity.DefaultRetention().Keep), now.Add(time.Minute))
	var rows []agentlog.Brief
	var first, last time.Time
	for _, e := range events {
		if e.CLI == cli && e.Session == session && e.Event == activity.EventResult && CallsRTA(e.Kind, e.Subject) {
			if first.IsZero() {
				first = e.At
			}
			last = e.At
		}
	}
	if !first.IsZero() {
		rows, _ = agentlog.RevealedBetween(first.Add(-revealLead), last.Add(revealLag))
	}
	used := map[int]bool{}
	places := map[string]Place{}
	for _, e := range events {
		if e.CLI != cli || e.Session != session {
			continue
		}
		switch e.Event {
		case activity.EventResult:
			p, ok := places[e.Cwd]
			if !ok {
				p = PlaceOf(e.Cwd, home)
				places[e.Cwd] = p
			}
			revealed := CallsRTA(e.Kind, e.Subject) && revealFor(rows, used, mcpTool(e.Subject), e.At)
			s.Observe(e, JudgeCall(e.Kind, e.Subject, e.Touched, p, CallsRTA(e.Kind, e.Subject), revealed))
		case activity.EventAsk:
			if s.Asked == nil {
				s.Asked = map[string]Leg{}
			}
			s.Asked[askKey(e)] = Leg{Kind: e.Kind, Subject: e.Subject, At: e.At}
		}
	}
}

// unopened stands in State.Unread for the bytes of a configuration that is there
// and could not be opened, which has no fingerprint.
const unopened = "unopened"

// readRules reads the rules again when the configuration's bytes changed
// since s last did. A file that does not read leaves the rules as they were read
// last: a typo mid-session neither turns a rule off nor on.
//
// A session that never read them has none on, and there is nothing to start it
// with: the rules another session read last are no configuration, and holding
// this one to them would keep a second copy of the file that no command shows and
// nobody can edit. Nor is the call held up, which would stop every agent on the
// machine over a typo. So the calls go on, and the person is told (rulesUnread).
func readRules(s *State) {
	fp, ok := config.Fingerprint()
	switch {
	case !ok:
		s.Unread = unopened
		return
	case fp == s.Unread:
		return
	case fp != s.Print:
		cfg, err := config.Load()
		if err != nil {
			s.Unread = fp
			return
		}
		s.Rules, s.Print = cfg.TrustedHooks().Rules.Resolved(), fp
	}
	s.Unread = ""
	delete(s.Given, rulesUnreadMark)
}

// PlaceOf is where a call in cwd ran, which its paths are read against.
func PlaceOf(cwd, home string) Place {
	return Place{Cwd: cwd, Project: ProjectRoot(cwd), Home: home, Temp: TempDirs()}
}

// mcpTool is the tool of an MCP call's server/tool subject.
func mcpTool(subject string) string {
	_, tool, _ := strings.Cut(subject, "/")
	return tool
}

// readPayload reads stdin to its end: the first MaxPayload bytes, and of the
// rest only its last tailSize. cut is how much of the payload comes before
// what was left out (Options.Head), 0 when nothing was.
func readPayload(stdin io.Reader) (payload []byte, cut int) {
	if stdin == nil {
		return nil, 0
	}
	head, err := io.ReadAll(io.LimitReader(stdin, MaxPayload))
	if err != nil || len(head) < MaxPayload {
		return head, 0
	}
	tail := lastOf(stdin, tailSize)
	if len(tail) == 0 {
		return head, 0
	}
	return append(head, tail...), len(head)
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
