package pluginhost

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

// flock is the system call the holds turn on, overridable so a test can have a
// sweep come in between a launch's look at a copy and its hold on it.
var flock = syscall.Flock

// held is the directory of every private copy this rta has started a plugin
// from, and of every stored build it has opened (holdStored), open and under a
// shared flock(2): what tells a sweep, this rta's or another's, that it is in
// use.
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
// A sweep that has claimed the directory first is waited for (share), which is
// as long as removing one directory takes, and what is held then is a directory
// that is gone: so the name is looked up again under the hold, and the directory
// made again where it is no longer the one that is held.
func holdCopy(dir string) error {
	if holding(dir) {
		return nil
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
		if !share(f) {
			_ = f.Close()
			return fmt.Errorf("another process has kept %s locked", dir)
		}
		if stillNames(dir, f) {
			hold(dir, f)
			return nil
		}
		_ = f.Close()
	}
}

// holding reports whether this rta holds dir, and lets go of a hold on a
// directory that has since been removed and made again.
func holding(dir string) bool {
	heldMu.Lock()
	defer heldMu.Unlock()
	f := held[dir]
	if f == nil {
		return false
	}
	if stillNames(dir, f) {
		return true
	}
	_ = f.Close()
	delete(held, dir)
	return false
}

// hold keeps f, dir open and shared, until this rta ends. Two launches of one
// plugin can both come here: either hold is as good as the other.
func hold(dir string, f *os.File) {
	heldMu.Lock()
	defer heldMu.Unlock()
	if was := held[dir]; was != nil {
		_ = was.Close()
	}
	held[dir] = f
}

// holdWait is how long share waits. A sweep has the lock while it removes one
// directory of one file, which takes milliseconds.
const holdWait = 500 * time.Millisecond

// share takes the shared lock on f, and reports whether nobody kept it from
// doing so for all of holdWait.
//
// **Not for as long as it takes.** A plugin may read the directory it runs from,
// and flock(2) asks for no more than that: a process it leaves behind can wait
// for the rta that started it to end and take the lock for itself. A launch that
// waited without a limit then never came back, no rta could start that plugin
// again, and one that was loading its plugins hung there. A plugin that does
// this is refused now, and nothing else is: the wait is under no lock of this
// rta's own.
//
// A filesystem with no flock(2) is no reason not to start a plugin: nothing is
// held on one, and the copy's age is all a sweep there has.
func share(f *os.File) bool {
	for until := time.Now().Add(holdWait); ; time.Sleep(5 * time.Millisecond) {
		if !errors.Is(lock(f, syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
			return true
		}
		if time.Now().After(until) {
			return false
		}
	}
}

// holdStored holds the directory of the stored build a plugin is opened from
// against ClaimStored, until this rta ends.
//
// An upgrade takes out the builds before the one it replaces, and an MCP server
// or a screen that has been open for a few upgrades still runs one of them. It
// needs the file for the reason a private copy does (held), and to start the
// plugin again after it stopped. Held from the moment the build is opened and
// not from its first launch: a declaration read from the cache starts nothing,
// and a server can offer a plugin for days before anybody calls it.
//
// For the same reason a build that went since it was looked up is refused here.
// Its declaration could still come from the cache, and the plugin would be on
// offer until the first call to it failed.
func holdStored(id Identity) error {
	if !Beneath(id.Path, ManagedStore()) {
		return nil
	}
	dir := filepath.Dir(id.Path)
	if holding(dir) {
		return nil
	}
	for {
		f, err := os.Open(dir)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the plugin at %s was removed while rta was starting it; run it again", id.Path)
		}
		if err != nil {
			// What keeps the directory from being read keeps the launch from
			// its file, and says so there.
			return nil //nolint:nilerr // not a reason of its own to refuse
		}
		if !share(f) {
			_ = f.Close()
			return fmt.Errorf("another process has kept %s locked", dir)
		}
		if stillNames(dir, f) {
			hold(dir, f)
			return nil
		}
		_ = f.Close()
	}
}

// ClaimStored takes dir, the directory of a stored build, for the caller to
// remove, and reports whether it may: not one that a running rta holds, this one
// included, and not one that cannot be looked at, since nothing then says that
// none does. No rta can open the build until release. A directory that is not
// there is free.
//
// On a filesystem with no flock(2) another rta's hold cannot be seen. What is
// asked there is whether an open server started with the build (Holds), and a
// screen that is open elsewhere is not known of.
func ClaimStored(dir string) (release func(), ok bool) {
	// Under the name the hold is kept by: Identify resolved it.
	if real, err := filepath.EvalSymlinks(dir); err == nil && holding(real) {
		return func() {}, false
	}
	return take(dir)
}

// take is ClaimStored as an rta that does not hold dir itself sees it.
func take(dir string) (release func(), ok bool) {
	f, err := os.Open(dir)
	if err != nil {
		return func() {}, errors.Is(err, os.ErrNotExist)
	}
	if errors.Is(lock(f, syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		_ = f.Close()
		return func() {}, false
	}
	return func() { _ = f.Close() }, true
}

// Holds reports whether another rta can see that this one holds the stored builds
// it opened, for a server's record to say (session.Record). It asks as that rta
// would: a filesystem can have no flock(2), or refuse the exclusive lock on a
// directory where it gives the shared one, as NFS does.
func Holds() bool {
	heldMu.Lock()
	dirs := slices.Collect(maps.Keys(held))
	heldMu.Unlock()
	for _, dir := range dirs {
		if !Beneath(dir, ManagedStore()) {
			continue
		}
		release, free := take(dir)
		release()
		return !free
	}
	return true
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
