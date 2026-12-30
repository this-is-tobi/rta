// Package activity keeps what the AI CLIs on this machine report to their own
// hooks — Claude Code's, GitHub Copilot CLI's — one JSON line per event, in a
// file per local day under the data directory.
//
// It is what the CLI said and nothing more. A hook runs inside the agent's own
// process and settings, so anything at the person's uid, the agent included,
// can append a line here or remove the hook that writes them. That is why the
// record is not sealed: a hash chain would show an edited line, but the cheap
// moves against this record are a forged line and a removed hook, which a
// chain does not catch, and a record that claimed more than it delivers would
// be worse than one that claims nothing — the agent ledger's own rule
// (internal/agentlog). Every page that shows it says whose report it is.
//
// What a line holds is decided by the hook receiver (internal/hook): metadata
// and a masked one-line subject, never an output, a file's contents or a full
// prompt. This package only stores, reads, ages and measures.
package activity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// Event is one thing a CLI reported. Field names are short because a line is
// written for every tool call an agent makes and read back by the thousand.
type Event struct {
	// V is the line's schema; a reader takes a newer one's fields it knows.
	V  int       `json:"v"`
	At time.Time `json:"at"`
	// CLI is the table entry the payload came from (internal/hook), and Via the
	// one whose hook received it when the two differ: Grok Build runs Claude
	// Code's hooks with its own payloads.
	CLI     string `json:"cli"`
	Via     string `json:"via,omitempty"`
	Session string `json:"session"`
	Event   string `json:"event"`
	// Tool is the CLI's own name for the tool, Kind what rta makes of it, and
	// Subject what it acted on, masked and cut.
	Tool    string `json:"tool,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Subject string `json:"subject,omitempty"`
	// Touched is what the call did, as the hook judged it from the whole of
	// what the CLI sent, of which Subject keeps a line: the Touched words
	// below, a space between them, and nothing of the call's own text. "" is an
	// event recorded before the hooks wrote it, or of a call nothing judges.
	Touched string `json:"touched,omitempty"`
	// Call is the CLI's id for one tool call, which pairs a call with its
	// result; Copilot CLI reports none.
	Call    string `json:"call,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Millis  int64  `json:"ms,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	// Title is a prompt's first line, masked and cut, when titles are kept.
	Title string `json:"title,omitempty"`
	// History is the CLI's own transcript file, by path: where tokens and cost
	// will be read from on demand, never copied here.
	History string `json:"history,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Said is what a hook's answer before a call said, word for word: the
	// question an ask put in the CLI's prompt, or what a tell told.
	Said string `json:"said,omitempty"`
}

// The events rta records, whatever each CLI calls them.
const (
	EventSessionStart  = "session.start"
	EventPrompt        = "prompt"
	EventCall          = "call"
	EventResult        = "result"
	EventTurnEnd       = "turn.end"
	EventSessionEnd    = "session.end"
	EventSubagentStart = "subagent.start"
	EventSubagentEnd   = "subagent.end"
	// EventAsk and EventTell are rta's own answers before a call: a rule that
	// put a question in the CLI's prompt, and one that told the person and the
	// agent. Reason names the rule, and Said what it said.
	EventAsk  = "ask"
	EventTell = "tell"
)

// What a tool call is, for counting and for choosing its subject.
const (
	KindShell  = "shell"
	KindRead   = "read"
	KindEdit   = "edit"
	KindSearch = "search"
	KindWeb    = "web"
	KindMCP    = "mcp"
	KindAgent  = "agent"
	KindOther  = "other"
)

// What a call touched (Event.Touched): input from outside, a secret, a way
// out, what it destroys and cannot give back, or, of a call that was read
// whole, nothing of those; and whether the hook did not read it to its end, or it
// runs a script that is not in it, which stands alone when nothing was found in
// what was read.
const (
	TouchedUntrusted   = "untrusted"
	TouchedSecret      = "secret"
	TouchedOutbound    = "outbound"
	TouchedDestructive = "destructive"
	TouchedNothing     = "none"
	TouchedInPart      = "partial"
)

// How a call ended. A call with no outcome had no result reported: denied at
// the CLI's own prompt, cut short, or still running.
const (
	OutcomeOK      = "ok"
	OutcomeFailed  = "failed"
	OutcomeStopped = "stopped"
	// OutcomeEnded is a call that returned, from a CLI that does not say how:
	// Codex reports a command that failed as it reports one that worked, and
	// a reader of its tool's output would be reading content.
	OutcomeEnded = "ended"
)

// Reasons rta gives an event of its own accord, beside the codes a CLI sends
// for a session's start and end.
const (
	// ReasonInterrupt is a turn the person stopped: the calls it left open
	// were stopped with it.
	ReasonInterrupt = "interrupt"
	// ReasonEachCall is a prompt reported before each model call rather than
	// once a turn (Antigravity's PreInvocation), so one that repeats the open
	// turn's words is that turn going on, not another.
	ReasonEachCall = "each-call"
)

// MaxLine is the most bytes one line takes, its newline included.
const MaxLine = 4096

// longestRead is the longest line a reader accepts: what this package writes
// is at most MaxLine, and a longer line is somebody else's.
const longestRead = 64 << 10

const dayLayout = "2006-01-02"

// Dir is where the day files are.
func Dir(dataDir string) string { return filepath.Join(dataDir, "activity") }

// StateDir is where the hooks keep what each session has touched since the
// person last let a send through (internal/hook), one small file a session:
// beside the record it is drawn from, and pruned with it.
func StateDir(dataDir string) string { return filepath.Join(Dir(dataDir), "state") }

func dayFile(dataDir string, day time.Time) string {
	return filepath.Join(Dir(dataDir), day.In(time.Local).Format(dayLayout)+".jsonl")
}

// errTooLong is an event that does not fit a line even with every optional
// field dropped.
var errTooLong = errors.New("activity: an event longer than a line")

// Append writes e as one line to the file of its local day.
//
// **No lock file, on purpose.** One write to a file opened O_APPEND is not
// interleaved with another writer's on Linux or macOS: both hold the file's
// lock for the whole write to a regular file, so two hooks writing at the same
// moment land as two whole lines, which TestParallelAppendsNeverTearALine
// holds on both. A lock file would buy nothing over that and cost the record
// events: Claude Code kills its background hooks when a session in print mode
// ends, and a lock left behind by a killed hook makes every hook after it wait
// out the staleness window.
//
// A hook killed inside its write, or a disk that fills in one, does leave a
// line cut short, and atomicfile.AppendLine starts the next on a line of its
// own, in that same one write. Two hooks that find the same cut line each do,
// which leaves a blank line that every reader here skips and none counts among
// the lines it could not read.
//
// The optional fields go, longest-lived first, before a line is refused: the
// event is the record, and its subject is what can be spared.
func Append(dataDir string, e Event) error {
	line, err := encode(e)
	for _, drop := range []func(*Event){
		func(e *Event) { e.Subject = "" },
		func(e *Event) { e.Title = "" },
		func(e *Event) { e.History = "" },
		func(e *Event) { e.Cwd = "" },
	} {
		if err != nil || len(line)+1 <= MaxLine {
			break
		}
		drop(&e)
		line, err = encode(e)
	}
	if err != nil {
		return err
	}
	if len(line)+1 > MaxLine {
		return errTooLong
	}
	if err := os.MkdirAll(Dir(dataDir), 0o700); err != nil {
		return err
	}
	return atomicfile.AppendLine(dayFile(dataDir, e.At), line, 0o600)
}

// encode is one line, without its newline. HTML is not escaped: the file is
// read by people as well as by rta, and `a > b` reads better as itself.
func encode(e Event) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Read returns the events from from to now, oldest first, and how many lines
// it could not read — a line cut by a full disk, one somebody else wrote. A
// record that does not exist yet is no events and no error.
func Read(dataDir string, from, now time.Time) (events []Event, skipped int, err error) {
	return read(dataDir, from, now, nil, "")
}

// ReadSession is Read for the sessions whose id starts with prefix.
//
// **One session's page is read from the whole record**, since it may be a
// month old, and parsing a month to keep a hundred lines is the 64 MiB read
// LastHeard avoids. So a line is parsed only when it holds the prefix as rta
// writes a session id — encoded as encode encodes it, so an id holding a
// quote or a non-ASCII rune is found too — and a line that does not is
// passed over at the speed of a byte search. The needle cannot match inside
// another field: a quote in a string is escaped, so `"session":"` occurs once
// in a line rta wrote, as that key.
//
// A line cut before it named its session may have been any session's: it is
// counted with the lines this one lost on a day this one has a line in, and on
// no other, where it would say of every session kept that something was lost.
func ReadSession(dataDir, prefix string, from, now time.Time) (events []Event, skipped int, err error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(prefix); err != nil {
		return nil, 0, err
	}
	quoted := bytes.TrimSuffix(bytes.TrimSuffix(b.Bytes(), []byte("\n")), []byte(`"`))
	return read(dataDir, from, now, append([]byte(sessionKey), quoted...), prefix)
}

// sessionKey is how the session's name begins in a line rta wrote.
const sessionKey = `"session":`

// lineStart is how every line rta wrote begins, which no string in one holds.
const lineStart = `{"v":`

// mayBeAnyones is whether a line, or a part of it, may have been any session's: a
// line cut before the quote that ends its session's name, alone or with the next
// one written behind it.
func mayBeAnyones(line []byte) bool {
	if bytes.Contains(line[1:], []byte(lineStart)) {
		return true
	}
	_, name, found := bytes.Cut(line, []byte(sessionKey+`"`))
	for i := 0; found && i < len(name); i++ {
		switch name[i] {
		case '\\':
			i++
		case '"':
			return false
		}
	}
	return true
}

// read is Read of the lines that hold needle, all of them when it is nil, kept
// when their session starts with prefix.
func read(dataDir string, from, now time.Time, needle []byte, prefix string) (events []Event, skipped int, err error) {
	last := startOfDay(now)
	for day := startOfDay(from); !day.After(last); day = day.AddDate(0, 0, 1) {
		n, err := readDay(dayFile(dataDir, day), from, needle, prefix, &events)
		skipped += n
		if err != nil {
			return events, skipped, err
		}
	}
	inorder.By(events, func(a, b Event) int { return a.At.Compare(b.At) })
	return events, skipped, nil
}

func readDay(path string, from time.Time, needle []byte, prefix string, events *[]Event) (skipped int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	// The lines that may have been any session's count once the day is known to
	// have one of those asked for.
	had, anyones := len(*events), 0
	lost := func(own bool) {
		if own {
			skipped++
		} else {
			anyones++
		}
	}
	defer func() {
		if len(*events) > had {
			skipped += anyones
		}
	}()
	r := bufio.NewReaderSize(f, longestRead)
	for {
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			lost(needle == nil)
			if err := skipLine(r); err != nil {
				return skipped, nil
			}
			continue
		}
		if own := needle == nil || bytes.Contains(line, needle); len(bytes.TrimSpace(line)) > 0 && (own || mayBeAnyones(line)) {
			var e Event
			if json.Unmarshal(line, &e) != nil || e.V < 1 || e.At.IsZero() {
				lost(own)
			} else if !e.At.Before(from) && strings.HasPrefix(e.Session, prefix) {
				*events = append(*events, e)
			}
		}
		if errors.Is(err, io.EOF) {
			return skipped, nil
		}
		if err != nil {
			return skipped, err
		}
	}
}

// skipLine reads past the rest of a line too long to keep.
func skipLine(r *bufio.Reader) error {
	for {
		_, err := r.ReadSlice('\n')
		if !errors.Is(err, bufio.ErrBufferFull) {
			return err
		}
	}
}

// Retention is how much of the record is kept: Keep of it by age, and at most
// MaxBytes of it in all.
type Retention struct {
	Keep     time.Duration
	MaxBytes int64
}

// DefaultRetention is 30 days and 64 MiB, what the record keeps until the
// config file says otherwise (hooks.keep, hooks.max_mb).
func DefaultRetention() Retention {
	return Retention{Keep: 30 * 24 * time.Hour, MaxBytes: 64 << 20}
}

type dayOnDisk struct {
	day  time.Time
	path string
	size int64
}

func days(dataDir string) ([]dayOnDisk, error) {
	entries, err := os.ReadDir(Dir(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []dayOnDisk
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		day, err := time.ParseInLocation(dayLayout, name, time.Local)
		if err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, dayOnDisk{day: day, path: filepath.Join(Dir(dataDir), entry.Name()), size: info.Size()})
	}
	inorder.By(out, func(a, b dayOnDisk) int { return a.day.Compare(b.day) })
	return out, nil
}

// Prune drops the days that ended more than Keep ago, then the oldest while
// the record is over MaxBytes. Today's file is never dropped: it is the one
// being written, and a cap smaller than one day's events keeps that day. A
// session's state goes when it was last written more than Keep ago, as
// the days it was drawn from do.
func Prune(dataDir string, r Retention, now time.Time) error {
	if err := pruneStates(dataDir, now.Add(-r.Keep)); err != nil {
		return err
	}
	all, err := days(dataDir)
	if err != nil {
		return err
	}
	today := startOfDay(now)
	cutoff := now.Add(-r.Keep)
	var kept []dayOnDisk
	var total int64
	for _, d := range all {
		if d.day.Before(today) && !d.day.AddDate(0, 0, 1).After(cutoff) {
			if err := os.Remove(d.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		kept = append(kept, d)
		total += d.size
	}
	for _, d := range kept {
		if total <= r.MaxBytes || !d.day.Before(today) {
			break
		}
		if err := os.Remove(d.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		total -= d.size
	}
	return nil
}

// stateName is what the hooks call a state file and the lock beside it: the
// client, and a digest of the session or of the plan it is about.
var stateName = regexp.MustCompile(`^[a-z0-9-]+-[0-9a-f]{16}\.json(\.lock)?$`)

// pruneStates removes the state files, and the locks beside them, last
// written before cutoff. Only regular files, and by their names: a link, a
// directory or another name here is nothing the hooks wrote, and is left as
// it is.
func pruneStates(dataDir string, cutoff time.Time) error {
	entries, err := os.ReadDir(StateDir(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !stateName.MatchString(atomicfile.NameFor(entry.Name())) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		path := filepath.Join(StateDir(dataDir), entry.Name())
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Extent is how far back the record goes and how much of it there is.
type Extent struct {
	Oldest time.Time
	Bytes  int64
	Files  int
}

// Measure says how far back the record goes: the start of its oldest day.
func Measure(dataDir string) (Extent, error) {
	all, err := days(dataDir)
	if err != nil || len(all) == 0 {
		return Extent{}, err
	}
	ext := Extent{Oldest: all[0].day, Files: len(all)}
	for _, d := range all {
		ext.Bytes += d.size
	}
	return ext, nil
}

func startOfDay(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}
