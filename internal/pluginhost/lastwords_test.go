package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/view"
)

// saying is what a plugin writes, as it reaches lastWords: a line in pieces, its end
// in a call of its own.
func saying(t *testing.T) (*lastWords, func(lines ...string)) {
	t.Helper()
	words := &lastWords{}
	return words, func(lines ...string) {
		for _, line := range lines {
			_, _ = words.Write([]byte(line))
			_, _ = words.Write([]byte("\n"))
		}
	}
}

// What a plugin says at error is kept for rta's own word on its failure: its
// last lines, after the status the process exited with, and nothing of what
// it says below error.
func TestAPluginsLastWordsAreKeptForRtasOwnReport(t *testing.T) {
	words, say := saying(t)
	if got := words.told(""); got != "" {
		t.Errorf("a plugin that said nothing told %q", got)
	}
	say("[ERROR] one", `{"@level":"error","@message":"two","@timestamp":"2026-09-29T10:00:00.000000Z"}`,
		"[ERROR] three", "[DEBUG] chatter", `{"@level":"info","@message":"chatter"}`, "chatter",
		"[ERROR] four", `{"@level":"ERROR","@message":"five"}`)
	want := "\nthe plugin exited: exit status 1" +
		"\nthe plugin wrote: two\n  [ERROR] three\n  [ERROR] four\n  five"
	if got := words.told("exit status 1"); got != want {
		t.Errorf("told %q, want %q", got, want)
	}
	var none *lastWords
	if got := none.told("signal: killed"); got != "\nthe plugin exited: signal: killed" {
		t.Errorf("no words told %q", got)
	}
}

// A panic is kept from its first line, which says what went wrong, and not
// from the end of its trace; a line that writes without end costs a bounded
// piece of itself, in memory as in what is told.
func TestAPanicIsKeptFromItsFirstLine(t *testing.T) {
	words, say := saying(t)
	say("[ERROR] earlier", "panic: boom", "", "goroutine 1 [running]:", "main.main()",
		"\t/src/main.go:9 +0x1d", "exit status 2")
	want := "\nthe plugin wrote: panic: boom\n  goroutine 1 [running]:\n  main.main()\n  \t/src/main.go:9 +0x1d"
	if got := words.told(""); got != want {
		t.Errorf("told %q, want %q", got, want)
	}

	long, _ := saying(t)
	for range 3 * lineLimit / 1024 {
		_, _ = long.Write([]byte("[ERROR] " + strings.Repeat("x", 1016)))
	}
	if len(long.line) > lineLimit {
		t.Errorf("a line without end is held at %d bytes", len(long.line))
	}
	_, _ = long.Write([]byte("\n[ERROR] next\n"))
	if got := long.told(""); len(got) > 2*wordLength+len("\nthe plugin wrote: \n  ") ||
		!strings.HasSuffix(got, "\n  [ERROR] next") {
		t.Errorf("a long line was kept as %d bytes: %.80q", len(got), got)
	}
}

// A line kept cut says it was cut. The refusal a plugin gives for a declaration
// the host will not load is one long sentence, and kept to wordLength bytes it
// ended in the middle of itself — "…at a machine it" — as though that were all
// it had said.
func TestALineKeptCutSaysSo(t *testing.T) {
	words, say := saying(t)
	say("[ERROR] "+strings.Repeat("word ", 100), "[ERROR] short")
	got := words.told("")
	lines := strings.Split(got, "\n  ")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "…") || strings.HasSuffix(lines[1], "…") {
		t.Errorf("told %q: want the long line marked cut and the short one left alone", got)
	}
}

// What a plugin writes to its stderr is read by nothing that panics on it.
// go-plugin, which rta reads those built before internal/frames through, parses every
// line as a JSON log entry and asserts that its "@message", "@level" and "@timestamp"
// are strings: a plugin that wrote {"@message":1} took the goroutine reading it down,
// and rta with it — every plugin it ran, an MCP server's included.
func TestAPluginsStderrIsReadByNothingThatPanicsOnIt(t *testing.T) {
	lines := []string{
		`{"@message":1,"@level":"error"}`,
		`{"@message":"m","@level":1}`,
		`{"@message":"m","@level":"error","@timestamp":1}`,
		`{"@message":{"a":1},"@level":"error"}`,
		"[ERROR] still read after them",
	}
	p := filepath.Join(t.TempDir(), "rta-plugin-shaped")
	script := "#!/bin/sh\n"
	for _, line := range lines {
		script += "echo '" + line + "' >&2\n"
	}
	if err := os.WriteFile(p, []byte(script+"exit 4\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	_, err := h.Open(context.Background(), p)
	h.CloseAll()
	if err == nil {
		t.Fatal("a script was accepted as a plugin")
	}
	// Before it answered, so what is said is its last lines as written; what
	// it said at error, read from the same lines, is what a process that ran is
	// judged by.
	for _, want := range []string{"exited before it answered: exit status 4", "\n  [ERROR] still read after them"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the launch's error does not say %q: %v", want, err)
		}
	}
	words, say := saying(t)
	say(lines...)
	if got, want := words.told(""), "\nthe plugin wrote: m\n  [ERROR] still read after them"; got != want {
		t.Errorf("what it said at error was read as %q, want %q", got, want)
	}
}

// A call whose process stopped under it ends in plugin.gone, with how the
// process exited and what it said on its way out: its stderr reaches no
// terminal, so this is the one place its author reads why.
func TestAPluginThatStopsUnderACallSaysHowAndWhy(t *testing.T) {
	_, c := open(t)
	// Started: a declaration the cache held opens with no process yet.
	if _, err := c.live(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, _ = c.proc.(*spawned).words.Write([]byte("[ERROR] dying words\n"))
	_ = commandOf(c).Process.Kill()
	verr := transportError(context.Background(), c.proc, "hello.greet", &frames.GoneError{Err: io.EOF})
	if verr.Code != "plugin.gone" {
		t.Fatalf("the call ended in %s: %s", verr.Code, verr.Message)
	}
	for _, want := range []string{"\nthe plugin exited: ", "\nthe plugin wrote: [ERROR] dying words"} {
		if !strings.Contains(verr.Message, want) {
			t.Errorf("plugin.gone does not say %q: %s", want, verr.Message)
		}
	}
}

// A call that races its plugin's death is reported as that death, whichever
// comes first: the connection closing under the call, or rta hearing that the
// process has exited. The call that read the closed connection first
// was said to have failed in talking to a plugin, which names no exit, none of
// what the plugin said and no restart, about one in eight of the calls made
// just after a kill. Each is either served by the restart a process known to be
// gone gets, or ends in plugin.gone.
func TestACallThatRacesAPluginsDeathIsReportedAsItsDeath(t *testing.T) {
	_, c := open(t)
	for i := range 30 {
		var up error
		for range 50 {
			if _, up = greetWith(t, c, "x"); up == nil {
				break
			}
		}
		if up != nil {
			t.Fatalf("run %d: the plugin did not come back up: %v", i, up)
		}
		c.mu.Lock()
		_ = commandOf(c).Process.Kill()
		c.mu.Unlock()

		_, err := greetWith(t, c, "y")
		if err == nil {
			continue
		}
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "plugin.gone" {
			t.Fatalf("run %d: a call just after a kill ended in %v, want plugin.gone", i, err)
		}
		if !strings.Contains(verr.Message, "\nthe plugin exited: ") {
			t.Errorf("run %d: plugin.gone does not say how the plugin exited: %s", i, verr.Message)
		}
	}
}

// launchChild names the plugin the child process of
// TestAPluginThatFailsToStartWritesNothingToTheTerminal launches.
const launchChild = "RTA_PLUGINHOST_TEST_LAUNCH"

// A plugin that fails to start writes nothing to rta's standard error: what
// it wrote and how it exited are in the error the launch returns, which every
// caller reports in rta's own words, and not on the operator's terminal beside
// rta's line about the same failure, before every command.
//
// The launch runs in a child process, and what is read is that process's own
// standard error, the file descriptor and not the variable: a plugin that was
// handed the descriptor itself, or a library that kept the os.Stderr the process
// started with, is seen by nothing less.
func TestAPluginThatFailsToStartWritesNothingToTheTerminal(t *testing.T) {
	if p := os.Getenv(launchChild); p != "" {
		h := New()
		_, err := h.Open(context.Background(), p)
		h.CloseAll()
		fmt.Println(err)
		return
	}
	p := filepath.Join(t.TempDir(), "rta-plugin-broken")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho '[ERROR] no config at /etc/x' >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestAPluginThatFailsToStartWritesNothingToTheTerminal$",
		"-test.count=1")
	child.Env = append(os.Environ(), launchChild+"="+p)
	var stdout, stderr bytes.Buffer
	child.Stdout, child.Stderr = &stdout, &stderr
	if err := child.Run(); err != nil {
		t.Fatalf("the launching process: %v\n%s%s", err, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("the launch wrote to standard error: %q", stderr.String())
	}
	for _, want := range []string{"exited before it answered: exit status 3", "the plugin wrote: [ERROR] no config at /etc/x"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("the launch's error does not say %q: %s", want, stdout.String())
		}
	}
}

// A plugin's last lines are kept whatever they say, as it wrote them, beside
// what it said at error: the last few, a panic's first few.
func TestAPluginsLastLinesAreKeptWhateverTheySay(t *testing.T) {
	words, say := saying(t)
	if got := words.wrote(true); got != "" {
		t.Errorf("a plugin that said nothing wrote %q", got)
	}
	say("one", "[DEBUG] two", "", `{"@level":"info","@message":"three"}`, "[ERROR] four", "five  ")
	want := "\nthe plugin wrote: [DEBUG] two\n  {\"@level\":\"info\",\"@message\":\"three\"}\n  [ERROR] four\n  five"
	if got := words.wrote(true); got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
	if got := words.wrote(false); got != "\nthe plugin wrote: [ERROR] four" {
		t.Errorf("at error it wrote %q", got)
	}

	panicked, say := saying(t)
	say("starting", "panic: boom", "", "goroutine 1 [running]:", "main.main()", "\t/src/main.go:9", "more")
	if got, want := panicked.wrote(true), "\nthe plugin wrote: panic: boom\n  goroutine 1 [running]:\n  main.main()\n  \t/src/main.go:9"; got != want {
		t.Errorf("a panic wrote %q, want %q", got, want)
	}
}

// launchedBothWays starts the script as a plugin the way rta launches one, under the
// sandbox on macOS, and unwrapped, as it runs everywhere else, and has check read what
// each launch said after the plugin's path.
func launchedBothWays(t *testing.T, script string, check func(t *testing.T, said string)) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rta-plugin-script")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := Identify(p)
	if err != nil {
		t.Fatal(err)
	}
	ways := map[string]func(h *Host) error{
		"launched": func(h *Host) error {
			_, err := h.Open(context.Background(), p)
			return err
		},
		"unwrapped": func(h *Host) error {
			cmd := exec.Command(id.Path)
			cmd.Env = Environ()
			harden(cmd)
			_, err := h.start(context.Background(), id, DenySet{}, nil, cmd)
			return err
		},
	}
	// Side by side, since what some scripts are launched for is to be waited on.
	said := map[string]error{}
	var mu sync.Mutex
	var both sync.WaitGroup
	for how, launch := range ways {
		both.Go(func() {
			h := New()
			defer h.CloseAll()
			err := launch(h)
			mu.Lock()
			defer mu.Unlock()
			said[how] = err
		})
	}
	both.Wait()
	for how, err := range said {
		t.Run(how, func(t *testing.T) {
			if err == nil {
				t.Fatal("a script was accepted as a plugin")
			}
			after, ok := strings.CutPrefix(err.Error(), id.Path)
			if !ok {
				t.Fatalf("the launch does not begin with the plugin: %v", err)
			}
			check(t, after)
		})
	}
}

// A plugin that exits before it answers is said to have, naming it, with how it
// exited and the last lines it wrote at any level, on its standard output or its
// standard error: that is all that anyone learns of why.
func TestAPluginThatExitsBeforeItAnswersIsSaidToHave(t *testing.T) {
	for _, tc := range []struct{ name, script, want string }{
		{"exits at once", "exit 1", " exited before it answered: exit status 1"},
		{"prints, then exits", "echo 'no config at /etc/x' >&2\necho '[DEBUG] looked in /etc' >&2\nexit 3",
			" exited before it answered: exit status 3" +
				"\nthe plugin wrote: no config at /etc/x\n  [DEBUG] looked in /etc"},
		{"prints on stdout, then exits", "echo 'unknown flag' >&2\necho 'usage: x [flags]'\nexit 2",
			" exited before it answered: exit status 2" +
				"\nthe plugin wrote: unknown flag\n  usage: x [flags]"},
		{"ends well, which no plugin does", "echo done", " exited before it answered: exit status 0\nthe plugin wrote: done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launchedBothWays(t, tc.script, func(t *testing.T, said string) {
				if said != tc.want {
					t.Errorf("the launch said\n%s\nwant\n%s", said, tc.want)
				}
			})
		})
	}
}

// One that says something and goes on running is not said to have ended, and the
// signal rta ends it with is not reported as its way out: what is known is that it
// did not answer, and what it wrote.
func TestAPluginThatNeverAnswersIsSaidToHaveNot(t *testing.T) {
	// A second is ample to print a line in, but for a machine so busy that the script
	// had not started by then: that one is given more, once.
	for _, within := range []time.Duration{time.Second, 10 * time.Second} {
		giveUpAfter(t, within)
		busy := false
		launchedBothWays(t, "echo 'debug: starting'\nexec sleep 60", func(t *testing.T, said string) {
			unanswered := " did not answer within " + within.String()
			if said == unanswered && within == time.Second {
				busy = true
				return
			}
			if want := unanswered + "\nthe plugin wrote: debug: starting"; said != want {
				t.Errorf("the launch said\n%s\nwant\n%s", said, want)
			}
		})
		if !busy {
			return
		}
	}
}

// Nor one whose caller stopped waiting: that is the caller's doing, said as such, and
// the plugin is ended there and then.
func TestALaunchNobodyWaitsForAnyMoreIsSaidToBeOne(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rta-plugin-script")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	defer h.CloseAll()
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, stop)
	began := time.Now()
	_, err := h.Open(ctx, p)
	if !errors.Is(err, context.Canceled) || !strings.HasSuffix(err.Error(), ": stopped before it answered: context canceled") {
		t.Errorf("the launch said %v", err)
	}
	if took := time.Since(began); took > startTimeout-time.Second {
		t.Errorf("it took %s", took)
	}
}

// Nor is one that closes its connection and goes on running: nobody will answer, and
// that is said without waiting out the time an answer has.
func TestAPluginThatHangsUpIsSaidToHave(t *testing.T) {
	began := time.Now()
	launchedBothWays(t, "echo 'not today' >&2\nexec 3>&-\nexec sleep 60", func(t *testing.T, said string) {
		if want := " closed its connection to rta before it answered\nthe plugin wrote: not today"; said != want {
			t.Errorf("the launch said\n%s\nwant\n%s", said, want)
		}
	})
	if took := time.Since(began); took > 2*(killTimeout+grace) {
		t.Errorf("two plugins that hung up took %s", took)
	}
}

// sandbox-exec's own line, when it cannot run the plugin, is what says why,
// and it has no level: a plugin whose interpreter is not there.
func TestTheSandboxsOwnWordOnAPluginItCannotRunIsKept(t *testing.T) {
	if err := available(); err != nil || !Confined() {
		t.Skip("no sandbox wrapper here")
	}
	p := filepath.Join(t.TempDir(), "rta-plugin-gone")
	if err := os.WriteFile(p, []byte("#!/nonexistent/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := Identify(p)
	if err != nil {
		t.Fatal(err)
	}
	h := New()
	defer h.CloseAll()
	_, err = h.launch(context.Background(), id, DenySet{}, nil)
	if err == nil {
		t.Fatal("a plugin that cannot run was launched")
	}
	for _, want := range []string{id.Path + " exited before it answered: exit status 71",
		"\nthe plugin wrote: sandbox-exec: execvp() of '" + id.execPath() + "' failed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the launch does not say %q: %v", want, err)
		}
	}
}
