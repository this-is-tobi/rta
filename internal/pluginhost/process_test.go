package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// stubbed is a process that is none, for a test to put in a type that answers the
// calls the test is about.
type stubbed struct{ process }

func (stubbed) alive() bool             { return true }
func (stubbed) gone(time.Duration) bool { return false }

// commandOf is the command c's process was started with.
func commandOf(c *Client) *exec.Cmd { return c.proc.(*spawned).cmd }

// leftovers is what a plugin has in tmp, the TMPDIR it was started with: everything but
// the data directory a test may keep there.
func leftovers(t *testing.T, tmp string) []string {
	t.Helper()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		if e.Name() != "data" {
			left = append(left, e.Name())
		}
	}
	return left
}

// shell starts script as rta starts a plugin, unwrapped, and does not ask it anything.
// The connection is descriptor 3 in it.
func shell(t *testing.T, script string) *spawned {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = Environ()
	harden(cmd)
	p, err := spawn(Identity{Path: "/plugins/script"}, cmd, DenySet{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.end)
	return p
}

// What a plugin is started with: its connection, named in its environment, nothing on
// its standard input, and nothing of it left on the disk.
func TestAPluginIsStartedWithItsConnectionAndNothingElse(t *testing.T) {
	bin := hello(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	h := New()
	t.Cleanup(h.CloseAll)
	if _, err := h.Open(context.Background(), bin); err != nil {
		t.Fatal(err)
	}
	if left := leftovers(t, tmp); len(left) != 0 {
		t.Errorf("a running plugin has %v in TMPDIR", left)
	}

	out := filepath.Join(t.TempDir(), "out")
	p := shell(t, "read -r line; echo \"in: $line, ${RTA_PLUGIN}\" > "+out+"; test -S /dev/fd/3 && echo a socket >> "+out)
	if !p.gone(10 * time.Second) {
		t.Fatal("the script went on, so its standard input did not end")
	}
	if raw, err := os.ReadFile(out); err != nil || !strings.HasPrefix(string(raw), "in: , fd:3\n") {
		t.Errorf("the script read %q (%v)", raw, err)
	}
}

// leaving is the words in front of a command that take it out of the plugin's process
// group, and so out of reach of what ends the plugin.
func leaving(t *testing.T) string {
	t.Helper()
	if path, err := exec.LookPath("setsid"); err == nil {
		return path
	}
	path, err := exec.LookPath("perl")
	if err != nil {
		t.Skip("neither setsid nor perl is here to leave the process group with")
	}
	return path + ` -e 'setpgrp(0, 0); exec @ARGV'`
}

// The end of the process is the end of the connection, whoever still holds the other
// side of it: a program the plugin started, for as long as that one lives. A call
// waits for no answer from it.
func TestACallEndsWithTheProcessWhoeverHoldsItsConnection(t *testing.T) {
	p := shell(t, leaving(t)+" sleep 10 >/dev/null 2>&1 & exit 5")
	began := time.Now()
	_, err := p.Describe(context.Background(), nil, 0)
	var gone *frames.GoneError
	if !errors.As(err, &gone) || !p.gone(0) {
		t.Fatalf("the call ended with %v, the process gone: %v", err, p.gone(0))
	}
	if took := time.Since(began); took > killTimeout {
		t.Errorf("it took %s to hear of it", took)
	}
	if verr := transportError(context.Background(), p, "x.y", err); verr.Code != "plugin.gone" ||
		!strings.HasSuffix(verr.Message, "\nthe plugin exited: exit status 5") {
		t.Errorf("the call was told %+v", verr)
	}
}

// It is so at once: a call made while the connection is still held by somebody else is
// made of a new process, and not of the one that ended.
func TestAProcessThatEndedIsNotAliveWhileItsConnectionIs(t *testing.T) {
	p := shell(t, leaving(t)+" sleep 10 >/dev/null 2>&1 & exit 5")
	if !p.gone(10 * time.Second) {
		t.Fatal("the script went on")
	}
	if p.alive() {
		t.Error("a process that ended is alive")
	}
}

// Both sides say which version of the connection they speak, so that what is added to
// it later is used only with somebody who knows it.
func TestAPluginIsToldTheVersionRtaSpeaks(t *testing.T) {
	asked := &askedStub{}
	if _, err := (&Client{proc: asked}).declaration(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if asked.protocol != frames.Protocol {
		t.Errorf("rta says it speaks %d, and speaks %d", asked.protocol, frames.Protocol)
	}
}

type askedStub struct {
	stubbed
	protocol uint32
}

func (s *askedStub) Describe(_ context.Context, q *rtav1.DescribeRequest, _ int) (*rtav1.DescribeResponse, error) {
	s.protocol = q.GetProtocol()
	return &rtav1.DescribeResponse{}, nil
}

// A plugin that sends what no plugin sends is not listened to any further, and the
// next call starts it again. What it did is said, and not that it ended, which it had
// not.
func TestAPluginThatBreaksTheConnectionIsNotCalledAgain(t *testing.T) {
	p := shell(t, `head -c 9 <&3 >/dev/null; printf 'nonsense, and more of it' >&3; exec sleep 60`)
	_, err := p.Describe(context.Background(), nil, 0)
	var broken *frames.BrokenError
	if !errors.As(err, &broken) {
		t.Fatalf("the call ended with %v", err)
	}
	if p.alive() {
		t.Error("it would be called again")
	}
	if verr := transportError(context.Background(), p, "x.y", err); verr.Code != "plugin.transport" ||
		!strings.Contains(verr.Message, "it sent an answer to call ") {
		t.Errorf("the call was told %+v", verr)
	}
	// Nor does it go on by itself until somebody has use for the plugin again.
	if !p.ended(grace + killTimeout) {
		t.Error("it is still running")
	}
	if p.gone(0) {
		t.Error("it is said to have ended by itself")
	}
}

// A plugin that crashed is told as one, with something it started still holding its
// output and rta about to end that: how it ended is the only account of why. The system
// kills one that takes too much memory by the signal rta sends itself.
func TestACrashIsThePluginsOwnWhateverRtaEndsAfterIt(t *testing.T) {
	for signal, tc := range map[string]struct {
		told string
		// raced is a crash that came between rta finding the plugin running and
		// the signal it sent it for that.
		raced bool
	}{
		"KILL": {"signal: killed", false},
		"SEGV": {"segmentation fault", true},
	} {
		p := shell(t, "sleep 60 & echo 'panic: boom' >&2; kill -"+signal+" $$")
		for deadline := time.Now().Add(10 * time.Second); !errors.Is(p.cmd.Process.Signal(syscall.Signal(0)), os.ErrProcessDone); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the script went on")
			}
		}
		if p.ended(0) {
			t.Fatal("it was collected while its output was held")
		}
		p.killed.Store(tc.raced)
		p.kill()
		if !p.gone(grace) {
			t.Errorf("%s: rta says that it ended it", signal)
		}
		if said := p.told(); !strings.Contains(said, tc.told) || !strings.Contains(said, "panic: boom") {
			t.Errorf("%s: its end is told as %q", signal, said)
		}
	}
}

// What a plugin started ends with it when it ends by itself too, and not when somebody
// next calls it, which may be never.
func TestWhatAPluginStartedEndsWithIt(t *testing.T) {
	child := filepath.Join(t.TempDir(), "child")
	p := shell(t, "sleep 60 & echo $! > "+child+"; exit 0")
	left, err := pidWritten(t, child, make(chan error))
	if err != nil {
		t.Fatal(err)
	}
	if !p.gone(10 * time.Second) {
		t.Fatal("the plugin went on")
	}
	for deadline := time.Now().Add(2 * time.Second); alive(left); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what it had started was still running")
		}
	}
}

// A TMPDIR that cannot hold a plugin's directory is refused by name: left as
// os.MkdirTemp's error it read "stat …: no such file or directory", as a plugin that had
// gone.
func TestATMPDIRThatCannotHoldADirectoryIsRefusedByName(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("TMPDIR", missing)
	dir, err := tempDir("rta-plugin-")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "plugin.tmpdir.unusable" {
		t.Fatalf("got %q and %v, want the plugin.tmpdir.unusable refusal", dir, err)
	}
	if !strings.Contains(verr.Message, missing) || !strings.Contains(verr.Hint, "exists") {
		t.Errorf("the refusal does not name TMPDIR and the fix: %s (%s)", verr.Message, verr.Hint)
	}
}

// The directory a plugin keeps its files in lies in one that every account may list, and
// what a plugin writes there is what its calls are about.
func TestATemporaryDirectoryIsItsOwnersAlone(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	dir, err := tempDir("rta-plugin-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeTemp(dir) })
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("made with mode %#o, want 0700", mode)
	}
}

// A directory its owner may not write to is what an unpacked archive often holds. It
// went on standing in TMPDIR for good, once for every process of that plugin.
func TestATemporaryDirectoryGoesWhateverIsInIt(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	outside := t.TempDir()
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	dir, err := tempDir("rta-plugin-")
	if err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(dir, "a", "b")
	if err := errors.Join(os.MkdirAll(deep, 0o700), os.WriteFile(filepath.Join(deep, "f"), nil, 0o400),
		os.Symlink(outside, filepath.Join(deep, "link")),
		os.Chmod(deep, 0), os.Chmod(filepath.Dir(deep), 0o500), os.Chmod(dir, 0o500)); err != nil {
		t.Fatal(err)
	}
	removeTemp(dir)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it is still there: %v", err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("what a link in it leads to was changed: %v, %v", info.Mode(), err)
	}
}

// A plugin says how deep the directories in its own go, and rta does not follow them for
// longer than it waits for the removal.
func TestOpeningUpEndsWhenNobodyWaitsForItAnyMore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	below := filepath.Join(dir, "below")
	if err := errors.Join(os.MkdirAll(below, 0o700), os.Chmod(below, 0o500)); err != nil {
		t.Fatal(err)
	}
	mode := func() os.FileMode {
		info, err := os.Stat(below)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	if openUp(dir, time.Now().Add(-time.Second)); mode() != 0o500 {
		t.Error("it went on")
	}
	if openUp(dir, time.Now().Add(time.Minute)); mode() != 0o700 {
		t.Error("it did not begin")
	}
}

// What was a directory when it was seen may be anything by the time it is opened, where
// a process of the plugin's is still there to see to it.
func TestWhatTookThePlaceOfADirectoryIsNotOpenedAsOne(t *testing.T) {
	tmp := t.TempDir()
	mine, other := filepath.Join(tmp, "mine"), filepath.Join(tmp, "other")
	kept := filepath.Join(other, "kept")
	if err := errors.Join(os.Mkdir(mine, 0o700), os.MkdirAll(kept, 0o700), os.Chmod(kept, 0o500),
		syscall.Mkfifo(filepath.Join(mine, "pipe"), 0o600), os.Symlink(kept, filepath.Join(mine, "link")),
		os.Symlink("other", filepath.Join(tmp, "beside"))); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(mine)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		until := time.Now().Add(time.Minute)
		openBelow(root, "pipe", until)
		openBelow(root, "link", until)
		_ = root.Chmod("link", 0o700)
		openUp(filepath.Join(tmp, "beside"), until)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it is waiting for somebody to write to the pipe")
	}
	if info, err := os.Stat(kept); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("a directory of somebody else's was changed: %v, %v", info.Mode(), err)
	}
}

// A plugin is told to end and has the time to: what it started is ended with it all
// the same, and one that takes no notice is killed.
func TestAPluginIsToldToEndBeforeItIsKilled(t *testing.T) {
	dir := t.TempDir()
	tidied, child := filepath.Join(dir, "tidied"), filepath.Join(dir, "child")
	p := shell(t, "sleep 60 & echo $! > "+child+"; cat <&3 >/dev/null; echo done > "+tidied)
	left, err := pidWritten(t, child, make(chan error))
	if err != nil {
		t.Fatal(err)
	}
	p.end()
	if _, err := os.Stat(tidied); err != nil {
		t.Errorf("it was killed before it had cleaned up: %v", err)
	}
	for deadline := time.Now().Add(2 * time.Second); alive(left); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what it had started was still running")
		}
	}

	deaf := shell(t, "exec sleep 60")
	began := time.Now()
	deaf.end()
	if took := time.Since(began); !deaf.ended(0) || took < grace || took > grace+killTimeout {
		t.Errorf("one that took no notice was ended after %s: %v", took, deaf.ended(0))
	}
}

// together is a process that ends once every other one has been told to.
type together struct {
	stubbed
	toEnd *sync.WaitGroup
}

func (p together) end() {
	p.toEnd.Done()
	p.toEnd.Wait()
}

// Every plugin of a host is told to end at the same time, and nobody waits for one after
// the other: each may take the whole of its grace.
func TestThePluginsOfAHostAreToldToEndTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New()
		var toEnd sync.WaitGroup
		for _, name := range []string{"a", "b", "c"} {
			toEnd.Add(1)
			h.running[name] = &Client{proc: together{toEnd: &toEnd}}
		}
		h.CloseAll()
		if len(h.running) != 0 {
			t.Errorf("a closed host still has %d plugins", len(h.running))
		}
	})
}

// A plugin that is stopped while rta sends it a call larger than a socket holds does
// not hold the caller past what the caller waits for.
func TestACallToAPluginThatReadsNothingEndsWithItsContext(t *testing.T) {
	p := shell(t, "exec sleep 60")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := p.Call(ctx, callRequest("x.y", plugin.NewRequest(map[string]any{"text": strings.Repeat("a", 8<<20)}, false, false)), 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the call ended with %v", err)
	}
	if verr := transportError(ctx, p, "x.y", err); verr.Code != "plugin.canceled" {
		t.Errorf("the call was told %+v", verr)
	}
}
