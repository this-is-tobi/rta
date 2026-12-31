package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// helperEnv names the script the helper process below runs as its kubectl.
const helperEnv = "RTA_TUNNEL_ORPHAN_HELPER"

// TestOrphanHelperProcess is the process the test below kills: it opens a
// forward through the real Open and then waits to be killed. It is a test only
// so the test binary can be its own helper, and does nothing unless it is
// asked to.
func TestOrphanHelperProcess(t *testing.T) {
	script := os.Getenv(helperEnv)
	if script == "" {
		t.Skip("a helper of the test below")
	}
	kubectl = script
	if _, verr := Open(context.Background(), "homelab-pg", Target{Kube: homelab}); verr != nil {
		fmt.Fprintln(os.Stderr, "open:", verr)
		os.Exit(3)
	}
	time.Sleep(time.Hour)
}

// running is whether pid is a process that is still doing anything: a zombie
// still answers signal 0, and in a container with nothing to reap it, the
// reparented child of a killed server stays one.
func running(pid int) bool {
	if !alive(pid) {
		return false
	}
	if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		if _, after, found := strings.Cut(string(raw), ") "); found && strings.HasPrefix(after, "Z") {
			return false
		}
	}
	return true
}

func waitDead(pid int, within time.Duration) bool {
	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if !running(pid) {
			return true
		}
	}
	return !running(pid)
}

// A port-forward is a listener on a loopback port into the operator's
// cluster, and a server killed outright — SIGKILL, the OOM killer — could not
// close it: the kubectl was in a process group of its own with nothing to tell
// it its parent was gone, and it went on forwarding with nobody watching. On
// Linux the kernel ends it with its parent. Where it cannot (macOS), the next
// start finds it and does.
func TestAKilledServersForwardDoesNotOutliveIt(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "pid")
	script := filepath.Join(dir, "kubectl")
	body := fmt.Sprintf("#!/bin/sh\necho 'Forwarding from 127.0.0.1:1 -> 5432'\necho $$ > %s\nwhile true; do sleep 0.05; done\n", marker)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", filepath.Join(dir, "data"))

	helper := exec.Command(os.Args[0], "-test.run=^TestOrphanHelperProcess$")
	helper.Env = append(os.Environ(), helperEnv+"="+script)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	forwardPID := 0
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if raw, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(raw)) != "" {
			forwardPID, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			break
		}
	}
	if forwardPID == 0 {
		_ = helper.Process.Kill()
		t.Fatal("the helper never opened its forward, so this proves nothing")
	}
	t.Cleanup(func() { _ = syscall.Kill(-forwardPID, syscall.SIGKILL); _ = syscall.Kill(forwardPID, syscall.SIGKILL) })

	// The script writes its marker the moment it runs, and the helper writes
	// the forward down just after starting it: a server killed between the two
	// leaves nothing for the next start to find, which is a window this test is
	// not about. It waits for the record, where one is kept, so what it kills
	// is a server with a forward in flight.
	if runtime.GOOS == "darwin" {
		record := filepath.Join(dir, "data", "forwards", strconv.Itoa(forwardPID)+".json")
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(record); err == nil {
				break
			}
		}
	}

	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()

	if runtime.GOOS == "darwin" {
		if !running(forwardPID) {
			t.Skip("this kernel ended the forward by itself")
		}
		if n := ReapOrphans(); n != 1 {
			t.Fatalf("the next start stopped %d forwards, want the one a killed server left", n)
		}
	}
	if !waitDead(forwardPID, 5*time.Second) {
		t.Fatal("the forward of a server that was killed is still running: a listener into the cluster nobody watches")
	}
}

// exiting gives the test a process of its own to end, since one that has hung up starts
// nothing any more.
func exiting(t *testing.T) {
	t.Helper()
	was := out
	out = newOutgoing()
	t.Cleanup(func() { out = was })
}

// ends fails the test unless what exited is closed by has ended soon.
func ends(t *testing.T, exited <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-exited:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s is still there", what)
	}
}

// soon fails the test unless it comes to reached before long.
func soon(t *testing.T, what string, reached func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !reached(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// left is how many forwards there are to be ended.
func left() int {
	out.mu.Lock()
	defer out.mu.Unlock()
	return len(out.forwards)
}

// A process that ends without waiting for its calls asks the forwards they had to end, and
// only those: one that has been closed is nobody's to signal any more.
func TestHangUpEndsTheForwardsThatAreLeft(t *testing.T) {
	exiting(t)
	fakeKubectl(t, "echo 'Forwarding from 127.0.0.1:1 -> 5432'\nexec sleep 60\n")
	var tuns []*Tunnel
	for range 3 {
		tun, verr := Open(context.Background(), "homelab-pg", Target{Kube: homelab})
		if verr != nil {
			t.Fatal(verr)
		}
		t.Cleanup(tun.Close)
		tuns = append(tuns, tun)
	}
	tuns[0].Close()
	if n := left(); n != 2 {
		t.Errorf("%d forwards are left of the three once one was closed", n)
	}
	HangUp()
	for _, tun := range tuns[1:] {
		ends(t, tun.exited, "a forward")
	}
}

// An ssh passes the end of its input on and waits for the server to be done, which for a
// database in the middle of a statement is when the statement is. So one is ended as a kubectl
// is, the one that carries a connection and the one that found out whether there is a way.
func TestHangUpEndsAnSSHWhoseServerIsBusy(t *testing.T) {
	for name, probed := range map[string]bool{"a connection": true, "the probe": false} {
		t.Run(name, func(t *testing.T) {
			exiting(t)
			dir := t.TempDir()
			first, pidFile := filepath.Join(dir, "probed"), filepath.Join(dir, "pid")
			if probed {
				fakeSSH(t, fmt.Sprintf("if [ ! -f %[1]s ]; then touch %[1]s; exit 0; fi\necho $$ > %[2]s\nexec sleep 60\n", first, pidFile))
			} else {
				fakeSSH(t, fmt.Sprintf("echo $$ > %s\nexec sleep 60\n", pidFile))
			}
			opened := make(chan *Tunnel, 1)
			go func() {
				tun, _ := Open(context.Background(), "bastion-vault", Target{SSH: bastion})
				opened <- tun
			}()
			if probed {
				tun := <-opened
				if tun == nil {
					t.Fatal("the forward did not come up")
				}
				t.Cleanup(tun.Close)
				conn, err := net.Dial("tcp", net.JoinHostPort(tun.Host, strconv.Itoa(tun.Port)))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
			}
			pid := 0
			soon(t, "no ssh was started", func() bool {
				raw, _ := os.ReadFile(pidFile)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				return pid != 0
			})
			HangUp()
			if !waitDead(pid, 20*time.Second) {
				t.Errorf("the ssh of %s is still there", name)
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		})
	}
}

// A child is there while it is still being started, and nobody knew of that one: rta was over
// before it had been written down, and it listened for good.
func TestHangUpWaitsForAForwardThatIsBeingStarted(t *testing.T) {
	exiting(t)
	cmd := exec.Command("/bin/sleep", "60")
	harden(cmd)
	// What every start of a program waits for.
	syscall.ForkLock.RLock()
	letStart := sync.OnceFunc(syscall.ForkLock.RUnlock)
	defer letStart()
	started := make(chan error, 1)
	exited := make(chan struct{})
	go func() {
		over, err := startPinned(cmd, false)
		started <- err
		if err == nil {
			<-over
		}
		close(exited)
	}()
	soon(t, "nobody knows of the start before it is over", func() bool {
		out.mu.Lock()
		defer out.mu.Unlock()
		return out.starting > 0
	})
	hungUp := make(chan struct{})
	go func() { HangUp(); close(hungUp) }()
	select {
	case <-hungUp:
		t.Error("nobody waited for the one that was being started")
	case <-time.After(50 * time.Millisecond):
	}
	letStart()
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	<-hungUp
	ends(t, exited, "the forward that was being started")
}

// Once a process has hung up it starts no other forward: a tile of the dashboard that comes to
// its call then would leave one behind.
func TestNothingIsStartedOnceItHasHungUp(t *testing.T) {
	exiting(t)
	fakeKubectl(t, "echo 'Forwarding from 127.0.0.1:1 -> 5432'\nexec sleep 60\n")
	HangUp()
	tun, verr := Open(context.Background(), "homelab-pg", Target{Kube: homelab})
	if verr == nil {
		tun.Close()
		t.Fatal("a forward came up")
	}
	if !strings.Contains(verr.Message, "rta is closing") {
		t.Errorf("refused with %q", verr.Message)
	}
	if _, err := startPinned(exec.Command("/bin/sleep", "60"), false); !errors.Is(err, errLeaving) {
		t.Errorf("a start ended with %v", err)
	}
}

// What calls through a forward was told that it stays, and logs in there once more to stop what
// it began: it is let finish for a moment, and is over before the port is somebody else's.
func TestWhatCallsThroughAForwardIsNotOutlivedByIt(t *testing.T) {
	t.Run("and is let finish", func(t *testing.T) {
		for takes, ended := range map[time.Duration]bool{insisted / 2: false, time.Hour: true} {
			synctest.Test(t, func(t *testing.T) {
				o := newOutgoing()
				killed := false
				done, err := o.through(func() { killed = true })
				if err != nil {
					t.Fatal(err)
				}
				time.AfterFunc(takes, done)
				began := time.Now()
				o.hangUp()
				if took := time.Since(began).Truncate(5 * time.Millisecond); took != min(takes, insisted) || killed != ended {
					t.Errorf("a call that takes %s: hung up after %s, its program ended: %v", takes, took, killed)
				}
			})
		}
	})
	t.Run("nor begins after it", func(t *testing.T) {
		o := newOutgoing()
		o.hangUp()
		if _, err := o.through(func() {}); !errors.Is(err, errLeaving) {
			t.Errorf("a call through a forward that was gone: %v", err)
		}
	})
	t.Run("and goes first", func(t *testing.T) {
		exiting(t)
		cmd := exec.Command("/bin/sleep", "60")
		harden(cmd)
		exited, err := startPinned(cmd, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { force(cmd) })
		done, err := Through(func() {
			if waitDead(cmd.Process.Pid, 100*time.Millisecond) {
				t.Error("the forward went ahead of what calls through it")
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		HangUp()
		ends(t, exited, "the forward")
	})
}

// Each connection through an ssh forward is an ssh of its own, and what stops a statement is said
// over one more: a call that is let finish gets it, though rta is on its way out.
func TestACallThatIsLetFinishStillConnectsThroughSSH(t *testing.T) {
	exiting(t)
	defer func(was time.Duration) { insisted = was }(insisted)
	insisted = time.Minute
	dir := t.TempDir()
	first := filepath.Join(dir, "probed")
	fakeSSH(t, fmt.Sprintf("if [ ! -f %[1]s ]; then touch %[1]s; exit 0; fi\nexec cat\n", first))
	tun, verr := Open(context.Background(), "bastion-vault", Target{SSH: bastion})
	if verr != nil {
		t.Fatal(verr)
	}
	t.Cleanup(tun.Close)
	done, err := Through(func() { t.Error("the call was cut short") })
	if err != nil {
		t.Fatal(err)
	}
	hungUp := make(chan struct{})
	go func() { HangUp(); close(hungUp) }()
	time.Sleep(20 * time.Millisecond)
	conn, err := net.Dial("tcp", net.JoinHostPort(tun.Host, strconv.Itoa(tun.Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	said := make([]byte, 5)
	if _, err := fmt.Fprintln(conn, "stop"); err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadFull(conn, said)
	done()
	if err != nil || string(said) != "stop\n" {
		t.Errorf("came back with %q, %v", said, err)
	}
	<-hungUp
	soon(t, "an ssh that is over is still there to be ended", func() bool { return left() == 0 })
}
