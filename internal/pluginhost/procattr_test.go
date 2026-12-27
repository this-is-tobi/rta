package pluginhost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/shutdown"
)

// scriptRunning is a plugin-shaped file that hands what it is given to a
// system program.
func scriptRunning(t *testing.T, program string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), BinaryName("rta-plugin-script"))
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec "+program+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// go-plugin kills the process it started and nothing else. A plugin that
// shells out — which is most of the interesting ones, and the entire exec
// tier — leaves its children running when it dies: still holding sockets,
// still holding the terminal, invisible to anything rta reports.
//
// This is the test that distinguishes reap(-pgid) from Kill(pid). Both make
// the plugin itself exit, so a test that only checked the plugin would pass
// against the broken version.
func TestReapTakesTheWholeProcessTree(t *testing.T) {
	id, err := Identify(scriptRunning(t, "/bin/sh"))
	if err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	deny, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}

	// A grandchild that outlives its parent, and the parent prints its pid
	// and exits — so by the time we read it, the only thing keeping the
	// grandchild reachable is the process group.
	//
	// The grandchild's stdout goes to /dev/null deliberately. Inherited, it
	// holds the pipe cmd.Output() is reading, so Output blocks for the full
	// sleep even though the child it started has long exited — which is the
	// same reason a real plugin's orphan can wedge a host that waits on
	// output rather than on the process.
	cmd := stagedCmd(t, id, deny, []string{"-c", "sleep 60 >/dev/null 2>&1 & echo $!; exit 0"})
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("spawning: %v", err)
	}
	grandchild, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("could not read the grandchild pid from %q: %v", out, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandchild, syscall.SIGKILL) })

	if !alive(grandchild) {
		t.Fatal("the grandchild was already gone, so this test proves nothing")
	}
	reap(cmd)

	deadline := time.Now().Add(5 * time.Second)
	for alive(grandchild) {
		if time.Now().After(deadline) {
			t.Fatalf("pid %d survived reap, so a plugin's children outlive it", grandchild)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The plugin has to land in its own process group, or reap's negative pid
// signals the group rta itself is in — which is the test runner, the shell,
// and everything else the user has open.
func TestAPluginGetsItsOwnProcessGroup(t *testing.T) {
	id, err := Identify("/bin/sh")
	if err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	deny, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	cmd := stagedCmd(t, id, deny, []string{"-c", "sleep 5"})
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setpgid {
		t.Fatal("Setpgid was not requested, so reap would signal rta's own group")
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reap(cmd) })

	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if own, err := syscall.Getpgid(os.Getpid()); err == nil && pgid == own {
		t.Errorf("the plugin shares rta's process group (%d): a reap would signal the test runner", pgid)
	}
}

func alive(pid int) bool {
	// Signal 0 tests for existence without delivering anything.
	return syscall.Kill(pid, 0) == nil
}

// A launch under way holds off a forced exit until it ends, and the exit then
// closes what it produced. A launch runs outside the host's lock, so the process
// it is starting is in no map CloseAll reads until it ends: an exit that closed
// the host meanwhile closed everything but that one, which then outlived rta in a
// process group of its own. Here for a launch nobody cancelled, which is the one
// that takes its time to end.
func TestALaunchUnderWayHoldsOffAForcedExit(t *testing.T) {
	giveUpAfter(t, 2*time.Second)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	p := filepath.Join(dir, "rta-plugin-silent")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	pid, opened := launchUnderWay(context.Background(), t, h, p, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })

	// The exit's order: settle, close the host, run the hooks.
	resume := shutdown.Settle()
	h.CloseAll()
	shutdown.Exiting()
	// A killed process stays a zombie until the wait go-plugin runs on it
	// collects it, and signal 0 reaches a zombie, so give that a moment.
	for deadline := time.Now().Add(2 * time.Second); alive(pid); {
		if time.Now().After(deadline) {
			t.Errorf("pid %d, still starting when the exit began, was running once it had closed the host", pid)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	resume()
	if err := <-opened; err == nil {
		t.Error("a plugin that never answered was opened")
	}
}

// Nor does a launch start once a forced exit has begun: the command it is for
// runs on after the exit has closed the host, and a process it started then
// was on no list the exit reads. Its Hold waits instead, for good in a process
// about to exit, and here until the settle is let go.
func TestNoLaunchStartsOnceAForcedExitHasBegun(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	p := filepath.Join(dir, "rta-plugin-late")
	if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	resume := shutdown.Settle()
	opened := make(chan error, 1)
	go func() {
		_, err := h.Open(context.Background(), p)
		opened <- err
	}()
	time.Sleep(time.Second)
	_, err := os.Stat(marker)
	resume()
	if err == nil {
		t.Error("a plugin was launched once the exit had begun")
	}
	<-opened
}

// A command cancelled while a plugin it started has yet to answer ends that plugin, and
// what the plugin had started, there and then. go-plugin's wait for a handshake reads no
// context, so ^C at a command whose plugin hung on its way up was kept waiting for the
// rest of the start limit and answered with a timeout nobody had waited out.
func TestACancelledCommandEndsAPluginThatIsStillStarting(t *testing.T) {
	was := startTimeout
	startTimeout = time.Hour
	t.Cleanup(func() { startTimeout = was })
	dir := t.TempDir()
	pidFile, childFile := filepath.Join(dir, "pid"), filepath.Join(dir, "child")
	p := filepath.Join(dir, "rta-plugin-silent")
	script := "#!/bin/sh\nsleep 60 &\necho $! > " + childFile + "\necho $$ > " + pidFile + "\nwait\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pid, opened := launchUnderWay(ctx, t, h, p, pidFile)
	child, err := pidWritten(t, childFile, opened)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = syscall.Kill(child, syscall.SIGKILL)
	})

	cancel()
	select {
	case err := <-opened:
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), p) {
			t.Errorf("the launch ended with %v, want the plugin and that its command was cancelled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the launch went on for a command that had been cancelled")
	}
	for name, pid := range map[string]int{"the plugin": pid, "what it had started": child} {
		for deadline := time.Now().Add(2 * time.Second); alive(pid); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("%s was still running once the launch had ended", name)
				break
			}
		}
	}
}

// Nor is a plugin started for a command that was cancelled before it came to it: a
// load under way when the signal arrives has the rest of the plugins still to start.
func TestACancelledCommandStartsNoPlugin(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rta-plugin-late")
	// A build of its own, so that no other test has had it started.
	if err := os.WriteFile(p, []byte("#!/bin/sh\n# "+p+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := Identify(p)
	if err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Open(ctx, p); !errors.Is(err, context.Canceled) {
		t.Errorf("the launch ended with %v, want that its command was cancelled", err)
	}
	// Read off the copy a launch runs, made before the process: a process started
	// and killed at once rarely gets as far as leaving a mark of its own.
	if _, err := os.Stat(id.execPath()); err == nil {
		t.Error("a launch was begun for a command that had been cancelled")
	}
}

// One that has answered is the host's, and not the call's that happened to start it:
// the calls after it are served by the same process.
func TestAPluginThatAnsweredOutlivesTheCallThatStartedIt(t *testing.T) {
	h := New()
	t.Cleanup(h.CloseAll)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, err := h.Open(ctx, hello(t))
	if err != nil {
		t.Fatal(err)
	}
	// A declaration read from the cache starts no process, so start one.
	if _, err := c.live(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	for deadline := time.Now().Add(100 * time.Millisecond); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		exited := c.client.Exited()
		c.mu.Unlock()
		if exited {
			t.Fatal("the plugin ended with the call that had started it")
		}
	}
}

// launchUnderWay opens the plugin at p, which writes its pid to pidFile and never
// answers, and returns once it runs, with what the launch will say.
//
// A launch that was given up before the script had run its first line, which the
// first run of a new file can take on a loaded machine, is asked for again: waiting
// on for its pid was waiting for a process already killed, and the test failed with
// "never started" and without the error that said so.
func launchUnderWay(ctx context.Context, t *testing.T, h *Host, p, pidFile string) (pid int, opened <-chan error) {
	t.Helper()
	var err error
	for range 4 {
		if err := os.RemoveAll(pidFile); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := h.Open(ctx, p)
			done <- err
		}()
		if pid, err = pidWritten(t, pidFile, done); err == nil {
			return pid, done
		}
	}
	t.Fatalf("the plugin never ran, and the last of its launches ended with: %v", err)
	return 0, nil
}

// pidWritten waits for the pid at path, or for the launch that was to write it to
// end first, whose error it then returns.
func pidWritten(t *testing.T, path string, launch <-chan error) (int, error) {
	t.Helper()
	for {
		raw, err := os.ReadFile(path)
		if err == nil && strings.HasSuffix(string(raw), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil {
				t.Fatalf("the plugin wrote %q for its pid", raw)
			}
			return pid, nil
		}
		select {
		case err := <-launch:
			if err == nil {
				t.Fatal("a plugin that never answers was opened")
			}
			return 0, err
		case <-time.After(10 * time.Millisecond):
		}
	}
}
