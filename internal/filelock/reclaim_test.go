package filelock

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// abandoned is a lock nobody holds, an hour old, and the file info a waiter
// judged it by.
func abandoned(t *testing.T) (path string, judged os.FileInfo) {
	t.Helper()
	path = lockPath(t)
	if err := os.WriteFile(path, []byte("1 abandoned\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	judged, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, judged
}

// Of the waiters that all found one lock abandoned, one breaks it: the others
// would each remove, by its name, whatever the first had put there since.
func TestALockIsBrokenByOneWaiterAtATime(t *testing.T) {
	path, judged := abandoned(t)
	other, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if err := breakStale(path, judged); err != nil {
		t.Errorf("a waiter behind another that is breaking the lock got %v, want its turn at the name", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the lock was broken beside a waiter already breaking it: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if err := breakStale(path, judged); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the lock is still there once nobody else is breaking it (%v)", err)
	}
}

// A waiter whose turn to break the lock comes after another's finds the lock
// that one took for itself, and that is what it has to look at.
func TestALockTakenBeforeAWaitersTurnToBreakItIsLeftAlone(t *testing.T) {
	path, judged := abandoned(t)
	successor := []byte("2 live and holding\n")
	turn := flock
	t.Cleanup(func() { flock = turn })
	flock = func(fd, how int) error {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(path, successor, 0o600); err != nil {
			t.Error(err)
		}
		return turn(fd, how)
	}
	if err := breakStale(path, judged); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, successor) {
		t.Errorf("the lock holds %q (%v), want the live holder's", got, err)
	}
}

// A lock that goes away as it is about to be removed was given back by a holder
// that was only slow. It is gone, which is what was wanted, and the caller was
// told that it cannot be removed.
func TestALockThatIsGoneByTheTimeItIsRemovedIsNotAnError(t *testing.T) {
	path, judged := abandoned(t)
	t.Cleanup(func() { remove = os.Remove })
	remove = func(name string) error {
		if err := os.Remove(name); err != nil {
			t.Error(err)
		}
		return os.Remove(name)
	}
	if err := breakStale(path, judged); err != nil {
		t.Errorf("a lock that is gone cannot be broken: %v", err)
	}
	// Refused is the other thing, and the caller's to hear about at once.
	path, judged = abandoned(t)
	remove = func(string) error { return syscall.EPERM }
	if err := breakStale(path, judged); !errors.Is(err, syscall.EPERM) {
		t.Errorf("a lock the system will not remove is %v, want its refusal", err)
	}
}

// A filesystem without flock(2) is no reason to leave every caller behind a
// lock nobody holds.
func TestALockIsBrokenWhereItsFilesystemHasNoFlock(t *testing.T) {
	path, _ := abandoned(t)
	turn := flock
	t.Cleanup(func() { flock = turn })
	flock = func(int, int) error { return syscall.ENOTSUP }
	release, err := Acquire(path, testLease, DefaultRetry, DefaultTimeout)
	if err != nil {
		t.Fatalf("a lock nobody holds was not reclaimed: %v", err)
	}
	release()
}

// waitersDir names the directory TestWaiterProcess finds its locks in, in the
// environment of the processes the test below starts.
const waitersDir = "FILELOCK_TEST_WAITERS_DIR"

// waitersLease is what the processes below take a lock for: long beside the
// moment they hold it, so that no pause of the machine makes a live holder of
// theirs look dead.
const waitersLease = 3 * time.Second

// Processes that all meet the locks a crash left behind take them in turn. With
// each removing by name the lock it had judged, one removed the lock another
// had just taken, and both went into the section the lock is there to guard.
//
// A race, so a run that passes proves little and one that fails is right: many
// locks and two waiters for each in every process, all at the same moment, are
// what makes it show. The tests above hold each of the steps by itself.
func TestProcessesThatFindTheSameLocksAbandonedTakeThemInTurn(t *testing.T) {
	const processes, locks = 3, 60
	dir := t.TempDir()
	for i := range locks {
		sub := filepath.Join(dir, fmt.Sprintf("%02d", i))
		if err := os.Mkdir(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(sub, "x.lock")
		if err := os.WriteFile(path, []byte("1 abandoned\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	type process struct {
		cmd   *exec.Cmd
		start io.WriteCloser
		says  *bufio.Reader
	}
	var started []process
	for range processes {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWaiterProcess$") //nolint:gosec // this test binary
		cmd.Env = append(os.Environ(), waitersDir+"="+dir)
		start, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		p := process{cmd, start, bufio.NewReader(out)}
		t.Cleanup(func() { _ = p.cmd.Process.Kill() })
		if line, err := p.says.ReadString('\n'); err != nil || line != "ready\n" {
			t.Fatalf("a waiter process said %q (%v), want that it is ready", line, err)
		}
		started = append(started, p)
	}
	for _, p := range started {
		if err := p.start.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range started {
		said, err := io.ReadAll(p.says)
		if werr := p.cmd.Wait(); err != nil || werr != nil || strings.Contains(string(said), "lock ") {
			t.Errorf("a waiter process ended with %v, %v and said:\n%s", err, werr, said)
		}
	}
}

// TestWaiterProcess is not a test: it is what each process of the one above
// runs, two callers for every lock.
func TestWaiterProcess(t *testing.T) {
	dir := os.Getenv(waitersDir)
	if dir == "" {
		t.Skip("run as a process of TestProcessesThatFindTheSameLocksAbandonedTakeThemInTurn")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*", "x.lock"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	var wg sync.WaitGroup
	for _, path := range paths {
		for range 2 {
			wg.Go(func() {
				if err := goInside(path); err != nil {
					fmt.Printf("lock %s: %v\n", filepath.Base(filepath.Dir(path)), err)
				}
			})
		}
	}
	wg.Wait()
}

// goInside takes the lock at path and stays a moment in the section it guards,
// which a file nobody else may have made stands for.
func goInside(path string) error {
	release, err := Acquire(path, waitersLease, DefaultRetry, 20*time.Second)
	if err != nil {
		return err
	}
	defer release()
	inside := filepath.Join(filepath.Dir(path), "inside")
	f, err := os.OpenFile(inside, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("two callers hold it at once")
	}
	if err != nil {
		return err
	}
	_ = f.Close()
	time.Sleep(5 * time.Millisecond)
	return os.Remove(inside)
}
