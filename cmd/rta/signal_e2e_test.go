//go:build linux || darwin

package main_test

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a signal does to the real process, whose exit status and whose stderr
// are the whole of the contract: a handler that never reads its context kept
// rta running after SIGTERM, `timeout 120 rta git blame . big.txt` on a large
// history among them.

// blocked starts rta on a command whose handler never reads its context —
// kv set reading a named pipe nobody writes to — and returns once rta has
// opened the pipe: past its startup, with its signal handling in place, and
// blocked in a read no context reaches. Readiness is the open, not a sleep,
// because the first run of a freshly built binary can take seconds to start
// on macOS, and a signal before main has caught it is its default action.
func blocked(t *testing.T) (*exec.Cmd, *lockedBuffer) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	fifo := filepath.Join(t.TempDir(), "value")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	cmd := exec.Command(binary, "kv", "set", "probe", "--file", fifo, "-o", "json")
	cmd.Env = append(os.Environ(),
		"RTA_DATA_DIR="+dataDir(t),
		"RTA_CONFIG="+filepath.Join(dataDir(t), "config.yaml"),
		"RTA_KV_PASSPHRASE=probe",
		"RTA_KV_IDENTITY=",
		"NO_COLOR=1",
	)
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	deadline := time.Now().Add(startsWithin)
	for {
		// A writer's non-blocking open fails until a reader has the pipe
		// open. Held, and never written to, for as long as the test runs.
		w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			t.Cleanup(func() { _ = w.Close() })
			return cmd, stderr
		}
		if time.Now().After(deadline) {
			t.Fatalf("rta never opened the pipe (stderr %q)", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// exit waits for cmd, and reports the status it exited with — -1 when a
// signal's default action ended it, which is what these tests rule out — and
// how long after since it took.
func exit(t *testing.T, cmd *exec.Cmd, since time.Time) (int, time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, time.Since(since)
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("still running 30s after the signal")
	}
	return 0, 0
}

// The command is given its grace to return on its own, and then rta exits
// without it: 143 for SIGTERM, 130 for SIGINT and 129 for SIGHUP, as a shell
// reports a process the signal stopped, with the reason as a coded error in the
// format asked for.
func TestASignalStopsACommandThatNeverReadsItsContext(t *testing.T) {
	for sig, want := range map[syscall.Signal]int{syscall.SIGTERM: 143, syscall.SIGINT: 130, syscall.SIGHUP: 129} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			cmd, stderr := blocked(t)
			sent := time.Now()
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			code, took := exit(t, cmd, sent)
			if code != want {
				t.Errorf("exit %d, want %d (stderr %q)", code, want, stderr.String())
			}
			// The grace is three seconds: not exited at once, and not long after.
			if took < 2*time.Second || took > 20*time.Second {
				t.Errorf("exited %s after the signal, want about three seconds", took)
			}
			var env map[string]any
			if err := json.Unmarshal([]byte(stderr.String()), &env); err != nil {
				t.Fatalf("stderr is not the json asked for (%v): %q", err, stderr.String())
			}
			if env["code"] != "core.signal" || !strings.Contains(env["message"].(string), "`rta kv set`") {
				t.Errorf("stderr = %v, want core.signal naming the command", env)
			}
		})
	}
}

// A second signal is somebody insisting, and exits at once, in the status of
// the signal that did it.
//
// SIGINT goes first and SIGTERM second, because the order is what holds the
// verdict when the pause between them is not enough. Two signals pending
// together are handed over lowest number first, by the kernel and again by
// the Go runtime, whatever order they were sent in. This sent SIGTERM and
// then SIGINT, with only the pause to let the first be read: a process that
// had not run by the time the second arrived read SIGINT first and exited
// 143 for the 130 asked for, as SIGTERM and SIGINT sent back to back do
// every time. Sent in ascending order, the order they are read in is the
// order they were sent in, read apart or together.
func TestASecondSignalExitsAtOnce(t *testing.T) {
	cmd, stderr := blocked(t)
	sent := time.Now()
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	code, took := exit(t, cmd, sent)
	if code != 143 || took > 2500*time.Millisecond {
		t.Errorf("exit %d %s after the first signal, want 143 well inside the grace (stderr %q)",
			code, took, stderr.String())
	}
}

// serving starts `rta mcp serve`, which answers to stdout when there is one, and returns once
// it listens. Its input stays open for as long as the test runs.
func serving(t *testing.T, stdout *os.File) (*exec.Cmd, io.Writer, *lockedBuffer) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	cmd := exec.Command(binary, "mcp", "serve", "--as", "probe")
	cmd.Env = append(os.Environ(), "RTA_DATA_DIR="+t.TempDir(), "NO_COLOR=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	deadline := time.Now().Add(startsWithin)
	for !strings.Contains(stderr.String(), "listening") {
		if time.Now().After(deadline) {
			t.Fatalf("the server never said it was listening: %q", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cmd, stdin, stderr
}

// A client that is gone ends the server as one that hangs up does, though another program has
// the other end of the server's input and no end of file comes. The first answer that nobody
// read ended rta there and then, by SIGPIPE, and the forward of every call under way was left.
func TestMCPServeStopsCleanlyWhenNobodyReadsItsAnswers(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd, stdin, stderr := serving(t, w)
	_, _ = w.Close(), r.Close()
	sent := time.Now()
	if _, err := io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",`+
		`"capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	if code, took := exit(t, cmd, sent); code != 0 {
		t.Errorf("exit %d after %s, want 0 (%v, stderr %q)", code, took, cmd.ProcessState, stderr.String())
	}
}

// A client may keep the server's standard error and never read it. Once that pipe was full, the
// call that had a line for it was never answered, and the server could not end.
func TestMCPServeAnswersAndEndsWhenNobodyReadsItsLog(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e builds the binary")
	}
	for name, last := range map[string]struct {
		message string
		code    int
	}{
		"the client hangs up":      {"", 0},
		"a message past the limit": {`{"jsonrpc":"2.0","id":3,"method":"ping","params":{"x":"` + strings.Repeat("a", 5<<20) + `"}}` + "\n", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = r.Close(), w.Close() })
			if err := w.SetWriteDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(make([]byte, 1<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("the pipe took a megabyte: %v", err)
			}
			cmd := exec.Command(binary, "mcp", "serve", "--as", "probe", "--consent", "--consent-wait", "1s")
			cmd.Env = append(os.Environ(), "RTA_DATA_DIR="+t.TempDir(), "NO_COLOR=1")
			cmd.Stderr = w
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout := &lockedBuffer{}
			cmd.Stdout = stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			if _, err := io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",`+
				`"capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}`+"\n"+
				`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+
				`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"note_add","arguments":{"title":"x"}}}`+"\n"); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(startsWithin); !strings.Contains(stdout.String(), `"id":2`); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the call was never answered: %q", stdout.String())
				}
			}
			sent := time.Now()
			// Refused in the middle, so the rest of it may find nobody there.
			_, _ = io.WriteString(stdin, last.message)
			_ = stdin.Close()
			if code, took := exit(t, cmd, sent); code != last.code {
				t.Errorf("exit %d after %s, want %d (%v)", code, took, last.code, cmd.ProcessState)
			}
		})
	}
}

// `mcp serve` stops on its own terms, as it did before any of this: SIGTERM
// ends the session and it exits 0 at once, with no deadline of the command
// line's in the way.
func TestMCPServeStillStopsCleanlyOnSIGTERM(t *testing.T) {
	cmd, _, stderr := serving(t, nil)
	sent := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	code, took := exit(t, cmd, sent)
	if code != 0 || took > 2*time.Second {
		t.Errorf("exit %d %s after SIGTERM, want 0 at once (stderr %q)", code, took, stderr.String())
	}
}

// A signal while the plugins load ends rta there: nothing has been done yet, and the
// command line it was given is not run for somebody who has just taken it back. The
// load waited for a plugin that hung on its way up to run out its start limit, called
// that a plugin that would not start, and rta then ran the command and exited 0.
func TestASignalWhileThePluginsLoadRunsNoCommand(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	env := installed(t, map[string]string{"silent": "touch " + started + "\nexec sleep 60"})
	for sig, want := range map[syscall.Signal]int{syscall.SIGTERM: 143, syscall.SIGINT: 130} {
		if err := os.RemoveAll(started); err != nil {
			t.Fatal(err)
		}
		// The flag is first because a line that opens with one loads every plugin, which
		// `rta note add` on its own does not.
		cmd := exec.Command(binary, "--no-color", "note", "add", "taken back")
		cmd.Env = env
		var stdout, stderr lockedBuffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		for deadline := time.Now().Add(startsWithin); ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the plugin never started (stderr %q)", stderr.String())
			}
		}
		sent := time.Now()
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		if code, took := exit(t, cmd, sent); code != want || took > 10*time.Second {
			t.Errorf("%v: exit %d after %s, want %d at once", sig, code, took, want)
		}
		if stdout.String() != "" || stderr.String() != "" {
			t.Errorf("%v: said %q and %q, want nothing", sig, stdout.String(), stderr.String())
		}
	}
	if r := runIn(t, append(env, "PATH=/usr/bin:/bin"), "note", "list"); strings.Contains(r.stdout, "taken back") {
		t.Errorf("the command ran: %s", r.stdout)
	}
}
