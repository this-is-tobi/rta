package hook

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
)

// isolated points everything the receiver could read or write at the test's
// own directories: the record, and the config file a session start reads.
func isolated(t testing.TB) (dataDir, configFile string) {
	t.Helper()
	dataDir = t.TempDir()
	configFile = filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_DATA_DIR", dataDir)
	t.Setenv("RTA_CONFIG", configFile)
	return dataDir, configFile
}

// receive runs the receiver as a CLI would and answers what it printed. It
// gives it a minute: what a test asks here is what a payload is made into, and
// a loaded machine running the race detector takes longer than an agent waits.
func receive(t *testing.T, stdin io.Reader, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if code := receiveWithin(time.Minute, args, stdin, &out); code != 0 {
		t.Fatalf("receiving %q answered %d, want 0", args, code)
	}
	return out.String()
}

func recorded(t *testing.T, dataDir string) []activity.Event {
	t.Helper()
	at := time.Now()
	events, skipped, err := activity.Read(dataDir, at.Add(-48*time.Hour), at.Add(time.Minute))
	if err != nil || skipped != 0 {
		t.Fatalf("reading the record: %d lines skipped, %v", skipped, err)
	}
	return events
}

// dayOnDisk writes a day file of the record as an older rta left it.
func dayOnDisk(t *testing.T, dataDir string, daysAgo int) string {
	t.Helper()
	day := time.Now().AddDate(0, 0, -daysAgo)
	path := filepath.Join(activity.Dir(dataDir), day.Format("2006-01-02")+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"v":1,"at":"` + day.Format(time.RFC3339) + `","cli":"claude","session":"old","event":"prompt"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestReceiveRecordsAnEvent(t *testing.T) {
	dir, _ := isolated(t)
	// A flag this rta does not know is one a later rta wrote into the hook
	// file: the event is still recorded.
	out := receive(t, bytes.NewReader(fixture(t, "claude/pre-bash.json")),
		"claude", "PreToolUse", "--from-a-later-rta", "--data", dir)
	if out != "" {
		t.Errorf("printed %q, want nothing", out)
	}
	events := recorded(t, dir)
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want 1: %+v", len(events), events)
	}
	e := events[0]
	if e.CLI != "claude" || e.Event != activity.EventCall || e.Session != claudeSession ||
		e.Call != "toolu_01ABC" || e.Tool != "Bash" || e.Kind != activity.KindShell {
		t.Errorf("recorded %+v", e)
	}
	if !strings.Contains(e.Subject, "psql") || strings.Contains(e.Subject, "s3cret") {
		t.Errorf("subject %q: want the command, masked", e.Subject)
	}
}

func TestReceiveKeepsNoPromptTitleWhenToldNot(t *testing.T) {
	dir, _ := isolated(t)
	receive(t, bytes.NewReader(fixture(t, "claude/prompt.json")), "claude", "UserPromptSubmit", "--data", dir, "--no-prompt-titles")
	events := recorded(t, dir)
	if len(events) != 1 || events[0].Event != activity.EventPrompt || events[0].Title != "" {
		t.Errorf("recorded %+v, want a prompt with no title", events)
	}
}

func TestReceiveAlwaysExitsZeroAndPrintsOnlyTheReply(t *testing.T) {
	dir, _ := isolated(t)
	pre := fixture(t, "claude/pre-bash.json")
	deep := `{"session_id":"deep","tool_name":"Bash","tool_input":` +
		strings.Repeat(`{"a":`, 100000) + `1` + strings.Repeat(`}`, 100000) + `}`
	for _, c := range []struct {
		name  string
		stdin []byte
		args  []string
	}{
		{"a CLI rta has no entry for", pre, []string{"nope", "PreToolUse", "--data", dir}},
		{"an event the entry does not record", pre, []string{"claude", "Nope", "--data", dir}},
		{"no event", pre, []string{"claude"}},
		{"no arguments", pre, nil},
		{"a --data with no directory", pre, []string{"claude", "PreToolUse", "--data"}},
		{"a payload that is not JSON", []byte("{{{{ not json"), []string{"claude", "PreToolUse", "--data", dir}},
		{"no payload", nil, []string{"claude", "PreToolUse", "--data", dir}},
		{"a payload nested 100000 deep", []byte(deep), []string{"claude", "PreToolUse", "--data", dir}},
	} {
		if out := receive(t, bytes.NewReader(c.stdin), c.args...); out != "" {
			t.Errorf("%s: printed %q", c.name, out)
		}
	}
	if os.Geteuid() == 0 {
		t.Skip("running as root: nothing is permission-denied")
	}
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) })
	if out := receive(t, bytes.NewReader(pre), "claude", "PreToolUse", "--data", readOnly); out != "" {
		t.Errorf("a data directory it cannot write: printed %q", out)
	}
}

// Antigravity reads a hook's standard output as JSON, and an empty object as
// no opinion: the receiver prints that for every event, recorded or not.
func TestAntigravityRepliesNoOpinion(t *testing.T) {
	dir, _ := isolated(t)
	for _, c := range []struct {
		name, event string
		stdin       []byte
	}{
		{"a tool call", "PreToolUse", fixture(t, "antigravity/pre-run-command.json")},
		{"an event it does not record", "PostInvocation", fixture(t, "antigravity/post-invocation.json")},
		{"a payload that is not JSON", "PreToolUse", []byte("{{{{ not json")},
	} {
		if out := receive(t, bytes.NewReader(c.stdin), "antigravity", c.event, "--data", dir); out != "{}" {
			t.Errorf("%s: printed %q, want {}", c.name, out)
		}
	}
	if events := recorded(t, dir); len(events) != 1 || events[0].Tool != "run_command" {
		t.Errorf("recorded %+v, want the one call", events)
	}
}

// stalled is a standard input nothing is ever written to, as a CLI that hung
// before writing its payload would leave it.
type stalled struct{ release chan struct{} }

func (s stalled) Read([]byte) (int, error) {
	<-s.release
	return 0, io.EOF
}

func TestReceiveAnswersWithinItsDeadline(t *testing.T) {
	isolated(t)
	stdin := stalled{release: make(chan struct{})}
	t.Cleanup(func() { close(stdin.release) })
	answered := make(chan int, 1)
	go func() {
		answered <- receiveWithin(50*time.Millisecond, []string{"claude", "PreToolUse"}, stdin, io.Discard)
	}()
	select {
	case code := <-answered:
		if code != 0 {
			t.Errorf("exit %d past the deadline, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting on a payload that never came, long past the deadline")
	}
}

// Claude Code gives the hooks of a session's end 1.5 seconds in all, and a
// timeout a plugin's hook names does not raise that (its hooks reference). A
// receiver still running then is cancelled rather than answered, on exactly
// the slow disk its deadline is there for, and an answer of 0 whatever
// happens is the one thing it promises.
func TestTheReceiverAnswersWithinClaudeCodesSessionEndBudget(t *testing.T) {
	const sessionEndBudget = 1500 * time.Millisecond
	if deadline >= sessionEndBudget {
		t.Errorf("the receiver's deadline is %v, want it under the %v Claude Code gives a session's end", deadline,
			sessionEndBudget)
	}
}

type panicking struct{}

func (panicking) Read([]byte) (int, error) { panic("a bug of rta's own") }

func TestReceiveAnswersZeroOverAPanicOfItsOwn(t *testing.T) {
	isolated(t)
	if code := Receive([]string{"claude", "PreToolUse"}, panicking{}, io.Discard); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
}

func TestReceiveRecordsAPayloadLargerThanItReads(t *testing.T) {
	dir, _ := isolated(t)
	payload := `{"session_id":"` + claudeSession + `","cwd":"/w/rta","hook_event_name":"PostToolUse",` +
		`"tool_name":"Bash","tool_input":{"command":"cat big.log"},` +
		`"tool_response":{"stdout":"` + strings.Repeat("SECRET output ", 5<<20/14) + `"},` +
		`"tool_use_id":"toolu_big","duration_ms":12}`
	stdin := bytes.NewReader([]byte(payload))
	receive(t, stdin, "claude", "PostToolUse", "--data", dir)
	if stdin.Len() != 0 {
		t.Errorf("%d bytes of the payload left unread: the CLI writing them would meet a closed pipe", stdin.Len())
	}
	events := recorded(t, dir)
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want 1", len(events))
	}
	e := events[0]
	if e.Session != claudeSession || e.Tool != "Bash" || e.Call != "toolu_big" || e.Outcome != activity.OutcomeOK {
		t.Errorf("recorded %+v", e)
	}
	if e.Subject != "" {
		t.Errorf("subject %q from a payload read in part", e.Subject)
	}
}

func TestReceiveReadsTheConfigOnlyOnASessionStart(t *testing.T) {
	dir, configFile := isolated(t)
	if err := os.WriteFile(configFile, []byte("hooks:\n  keep: 1d\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	monthAgo, daysAgo := dayOnDisk(t, dir, 40), dayOnDisk(t, dir, 3)
	receive(t, bytes.NewReader(fixture(t, "claude/pre-bash.json")), "claude", "PreToolUse", "--data", dir)
	if !exists(monthAgo) || !exists(daysAgo) {
		t.Fatal("a tool call pruned the record: only a session start does")
	}
	receive(t, bytes.NewReader(fixture(t, "claude/session-start.json")), "claude", "SessionStart", "--data", dir)
	if exists(monthAgo) || exists(daysAgo) {
		t.Error("a session start kept days older than hooks.keep: 1d")
	}
	if n := len(recorded(t, dir)); n != 2 {
		t.Errorf("today holds %d events, want the call and the session start", n)
	}
}

// A config file that does not read says nothing of what the person keeps, and
// a day pruned on a guess is not undone: the event is recorded and nothing is
// pruned.
func TestReceivePrunesNothingWhenTheConfigDoesNotRead(t *testing.T) {
	dir, _ := isolated(t)
	t.Setenv("RTA_CONFIG", t.TempDir())
	monthAgo := dayOnDisk(t, dir, 40)
	receive(t, bytes.NewReader(fixture(t, "claude/pre-bash.json")), "claude", "PreToolUse", "--data", dir)
	receive(t, bytes.NewReader(fixture(t, "claude/session-start.json")), "claude", "SessionStart", "--data", dir)
	if !exists(monthAgo) {
		t.Error("a session start pruned with a config file it could not read")
	}
	if n := len(recorded(t, dir)); n != 2 {
		t.Errorf("today holds %d events, want 2", n)
	}
}

func FuzzReceive(f *testing.F) {
	for _, name := range []string{"claude/pre-bash.json", "claude/post-bash.json", "claude/session-start.json",
		"claude/pre-mcp.json", "copilot/post-bash.json", "copilot/session-start.json", "grok/pre-shell.json",
		"antigravity/pre-call-mcp.json", "antigravity/post-failure.json", "antigravity/subagent-start.json",
		"codex/pre-patch.json", "codex/post-bash.json"} {
		f.Add(fixture(f, name))
	}
	f.Add([]byte(""))
	f.Add([]byte(`{"session_id":`))
	f.Add([]byte(`{"toolCall":{"name":{"args":1}},"rootConversationId":[]}`))
	isolated(f)
	f.Fuzz(func(t *testing.T, payload []byte) {
		dir := t.TempDir()
		for _, run := range []struct{ cli, event, reply string }{
			{"claude", "PreToolUse", ""}, {"claude", "PostToolUse", ""}, {"claude", "SessionStart", ""},
			{"antigravity", "PreToolUse", "{}"}, {"antigravity", "PostToolUse", "{}"},
			{"antigravity", "SessionStart", "{}"}, {"codex", "PreToolUse", ""},
		} {
			var out bytes.Buffer
			if code := Receive([]string{run.cli, run.event, "--data", dir}, bytes.NewReader(payload), &out); code != 0 || out.String() != run.reply {
				t.Fatalf("%s %s: exit %d, printed %q", run.cli, run.event, code, out.String())
			}
		}
	})
}

// A tool call is the receiver's common case; a session start adds the config
// file's read and the prune.
func BenchmarkReceive(b *testing.B) {
	dir, _ := isolated(b)
	for _, c := range []struct{ event, file string }{
		{"PreToolUse", "claude/pre-bash.json"},
		{"SessionStart", "claude/session-start.json"},
	} {
		payload := fixture(b, c.file)
		b.Run(c.event, func(b *testing.B) {
			for b.Loop() {
				Receive([]string{"claude", c.event, "--data", dir}, bytes.NewReader(payload), io.Discard)
			}
		})
	}
}
