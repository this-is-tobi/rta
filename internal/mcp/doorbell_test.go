package mcp

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/internal/testenv"
)

// notifier puts a program of that body on PATH in place of this desktop's, and returns the
// directory it can write to as $dir.
func notifier(t *testing.T, body string) string {
	t.Helper()
	name := notify.NotifySend
	if runtime.GOOS == "darwin" {
		name = notify.Osascript
	}
	dir := testenv.Programs(t, map[string]string{name: body})
	// Not the rest of PATH: a machine with terminal-notifier would ring for real.
	onPath(t, dir)
	return dir
}

// onPath has the notifiers in dir be the ones a bell finds for as long as one rings.
//
// A bell ends by taking its notification away, by a program it looks up then, and that can be
// after the test is over: it found the next test's, which took away what that one still
// waited for, or the one of the machine the tests run on.
func onPath(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { ringing.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("a bell still rang 30s after its test ended")
		}
	})
}

// recordingNotifier is one that writes what it was asked to show, one argument per line, and
// returns the file it writes to. Under another name until it is whole, since whoever reads it
// waits for it to be there.
func recordingNotifier(t *testing.T) string {
	t.Helper()
	return filepath.Join(notifier(t, `for a in "$@"; do printf '%s\n' "$a"; done >> "$dir/part"; cp "$dir/part" "$dir/$$"; mv "$dir/$$" "$dir/shown"`+"\n"), "shown")
}

// written is what path holds once something has written it.
func written(t *testing.T, path string) string {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		raw, err := os.ReadFile(path)
		if err == nil {
			return string(raw)
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing was shown: %v", err)
		}
	}
}

// A call that joins a question the person was told of rings for nothing new, and
// an agent retrying in a loop would ring for as long as it did.
func TestTheDoorbellRingsOnceForIdenticalCalls(t *testing.T) {
	out := recordingNotifier(t)
	s := connect(t, Options{Consent: true, ConsentNotify: true, ConsentWait: 25 * time.Second})
	answered := identicalCalls(t, s, 4)
	waiting := theOneQuestion(t, 4)
	written(t, out)
	decideOn(t, waiting, false)
	answered()
	if rang := strings.Count(written(t, out), "needs your answer"); rang != 1 {
		t.Fatalf("four identical calls rang %d times for one question", rang)
	}
}

// The id is eight hex digits on a banner that is gone in seconds; the command
// finds the waiting call itself, so the banner carries none.
func TestTheDoorbellNamesTheCommandAndNoRequestId(t *testing.T) {
	out := recordingNotifier(t)
	req := consent.Request{ID: "0a1b2c3d", Deadline: time.Now().Add(time.Minute)}
	Options{}.ringDoorbell(t.Context(), "note.rm", req)

	shown := written(t, out)
	if !strings.Contains(shown, "note.rm needs your answer · rta agent approve\n") {
		t.Errorf("the doorbell does not read as the command that answers it: %q", shown)
	}
	if strings.Contains(shown, req.ID) || regexp.MustCompile(`\b[0-9a-f]{8}\b`).MatchString(shown) {
		t.Errorf("the doorbell still carries a request id: %q", shown)
	}
}

// A server runs for days, and a notifier that fails once is one that failed once.
func TestTheDoorbellRingsAfterItFailed(t *testing.T) {
	dir := notifier(t, `if [ ! -e "$dir/failed" ]; then : > "$dir/failed"; exit 1; fi; : > "$dir/rang"`+"\n")
	req := consent.Request{ID: "0a1b2c3d", Deadline: time.Now().Add(time.Minute)}
	Options{}.ringDoorbell(t.Context(), "note.rm", req)
	written(t, filepath.Join(dir, "failed"))
	Options{}.ringDoorbell(t.Context(), "note.rm", req)
	written(t, filepath.Join(dir, "rang"))
}

// hanging is a notifier that never answers, and what waits for it to be there: its process.
func hanging(t *testing.T) (pid func() int) {
	t.Helper()
	dir := notifier(t, `echo $$ > "$dir/part"; mv "$dir/part" "$dir/pid"; exec sleep 60`+"\n")
	return func() int {
		t.Helper()
		n, err := strconv.Atoi(strings.TrimSpace(written(t, filepath.Join(dir, "pid"))))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
}

// ends fails the test unless the process does, within seconds.
func ends(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the notifier still runs, for a call that waits no longer")
		}
	}
}

// Told by the process and not by a clock: a bell that is waited for has given its notifier
// up, and ended it, by the time it returns.
func TestTheDoorbellIsNotWaitedFor(t *testing.T) {
	pid := hanging(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	Options{}.ringDoorbell(ctx, "note.rm", consent.Request{ID: "0a1b2c3d", Deadline: time.Now().Add(time.Minute)})
	if err := syscall.Kill(pid(), 0); err != nil {
		t.Errorf("the notifier was gone when the bell returned (%v), so the call waited for it", err)
	}
	stop()
	ends(t, pid())
}

func TestTheDoorbellDoesNotOutliveItsQuestion(t *testing.T) {
	for name, allow := range map[string]bool{"a no": false, "a yes": true} {
		t.Run(name, func(t *testing.T) {
			pid := hanging(t)
			s := connect(t, Options{Consent: true, ConsentNotify: true, ConsentWait: 25 * time.Second})
			answered := identicalCalls(t, s, 1)
			waiting := theQuestion(t)
			rings := pid()
			decideOn(t, waiting, allow)
			answered()
			ends(t, rings)
		})
	}
}

// A person can have the notifications stay until they close them, and one that says an agent is
// waiting is taken away with the question: not before, and by the name it was sent under.
func TestTheDoorbellIsTakenAwayOnceNobodyWaits(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("notify-send is told how long a notification lasts")
	}
	for name, then := range map[string]string{"the notifier is done": "", "it is ended with the question": "exec sleep 60"} {
		t.Run(name, func(t *testing.T) {
			dir := testenv.Programs(t, map[string]string{notify.TerminalNotifier: `case "$1" in
-diagnose) echo "  authorization       authorized" ;;
-remove) echo "$2" > "$dir/part"; mv "$dir/part" "$dir/removed" ;;
*) while [ "$1" != -group ]; do shift; done; echo "$2" > "$dir/part"; mv "$dir/part" "$dir/sent"; ` + then + ` ;;
esac`})
			onPath(t, dir)
			s := connect(t, Options{Consent: true, ConsentNotify: true, ConsentWait: 25 * time.Second})
			answered := identicalCalls(t, s, 1)
			waiting := theQuestion(t)
			sent := written(t, filepath.Join(dir, "sent"))
			if !strings.Contains(sent, waiting.ID) {
				t.Errorf("it was sent under the name %q, which another question could have", sent)
			}
			time.Sleep(300 * time.Millisecond)
			if _, err := os.Stat(filepath.Join(dir, "removed")); err == nil {
				t.Error("it was taken away while the call waits")
			}
			decideOn(t, waiting, false)
			answered()
			if removed := written(t, filepath.Join(dir, "removed")); removed != sent {
				t.Errorf("what was taken away is %q, and was sent as %q", removed, sent)
			}
		})
	}
}

// The bell is the question's and not the first call's: an agent that gave up on that one and
// sent it again waits on the same question, for which nobody was rung where the notifier was
// not up yet.
func TestTheDoorbellRingsForTheCallThatStillWaits(t *testing.T) {
	dir := notifier(t, `: > "$dir/started"; awaits "$dir/go"; : > "$dir/rang"`+"\n")
	s := connect(t, Options{Consent: true, ConsentNotify: true, ConsentWait: 25 * time.Second})
	ctx, giveUp := context.WithCancel(t.Context())
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = s.CallTool(ctx, &sdk.CallToolParams{Name: "demo_item_reveal", Arguments: map[string]any{"key": "db-password"}})
	}()
	written(t, filepath.Join(dir, "started"))
	answered := identicalCalls(t, s, 1)
	theOneQuestion(t, 2)
	giveUp()
	<-first
	// One call on a question goes without the number.
	waiting := theOneQuestion(t, 0)
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	written(t, filepath.Join(dir, "rang"))
	decideOn(t, waiting, false)
	answered()
}
