package pluginhost

import (
	"errors"
	"os"
	"sync"
	"syscall"
)

// flock is the system call the holds turn on, overridable so a test can have a
// sweep come in between a launch's look at a copy and its hold on it.
var flock = syscall.Flock

// held is the directory of every private copy this rta has started a plugin
// from, open and under a shared flock(2): what tells a sweep, this rta's or
// another's, that the copy is in use.
//
// **A plugin needs the name it was started by, and not only the file.**
// Unlinking a running program leaves it its inode, and on Linux that is all it
// asks for. On macOS the system looks the program up by its path when it first
// has a certificate to verify, and one whose copy had been swept by then
// failed every HTTPS call it made. A copy's age says nothing of that: it is
// when the plugin was last started, and an MCP server starts one and keeps it
// for days.
//
// Held until this rta ends, not until the plugin does. A plugin that stopped is
// started again from the same copy, and the kernel lets go of a lock with the
// process that has it, however that ends, so there is nothing to clean up after
// a crash and nothing here for Close to forget.
var (
	heldMu sync.Mutex
	held   = map[string]*os.File{}
)

// holdCopy makes dir, the directory of a private copy, and holds it against
// every sweep.
//
// A sweep that has claimed the directory first is waited for, which is as long
// as removing one directory takes, and what is held then is a directory that is
// gone: so the name is looked up again under the hold, and the directory made
// again where it is no longer the one that is held.
func holdCopy(dir string) error {
	heldMu.Lock()
	defer heldMu.Unlock()
	if f := held[dir]; f != nil {
		if stillNames(dir, f) {
			return nil
		}
		_ = f.Close()
		delete(held, dir)
	}
	for {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		f, err := os.Open(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		// A filesystem with no flock(2) is no reason not to start a plugin:
		// nothing is held on one, and the copy's age is all a sweep there has.
		_ = lock(f, syscall.LOCK_SH)
		if stillNames(dir, f) {
			held[dir] = f
			return nil
		}
		_ = f.Close()
	}
}

// claim takes dir, a directory judged stale, for the caller to remove, and
// reports whether it may: not one that a running rta holds, and not one that
// was started and let go of, or replaced, since it was judged. No launch can
// take the directory until release.
func claim(dir string) (release func(), ok bool) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false
	}
	if errors.Is(lock(f, syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		_ = f.Close()
		return nil, false
	}
	if info, err := f.Stat(); err != nil || !isStale(info) || !stillNames(dir, f) {
		_ = f.Close()
		return nil, false
	}
	return func() { _ = f.Close() }, true
}

// lock is flock, asked again when a signal interrupted the wait.
func lock(f *os.File, how int) error {
	for {
		if err := flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// stillNames reports whether dir is still the directory f was opened on.
func stillNames(dir string, f *os.File) bool {
	was, err := f.Stat()
	if err != nil {
		return false
	}
	is, err := os.Stat(dir)
	return err == nil && os.SameFile(was, is)
}
