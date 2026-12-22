// Package filelock serializes read-modify-write access to a file-backed
// resource across processes and goroutines: a sentinel file next to the
// resource, published exactly once, held by whichever caller's token ends up
// in it.
//
// Extracted from internal/grant, which built and proved this mechanism first
// for grants.json — two MCP tool calls spending the same one-time grant at
// once, or two `rta mcp serve` processes sharing one data directory, must not
// both see a resource unspent/unedited and both succeed. builtin/kv's store
// has the identical shape: load, mutate, save, with nothing between the load
// and the save stopping a second writer from doing the same and one of them
// silently losing. Rather than growing a second, independently-maintained
// copy of this logic, both now share one.
package filelock

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Defaults match what internal/grant used before this package existed.
//
// Variables rather than constants for one reason, and it is not
// configuration: a race-instrumented build, or one built with the slowhost
// tag, raises the two durations that bound waiting (see slow.go). Nothing
// else writes to them, and the values below are what every real invocation
// uses.
var (
	DefaultStale   = 5 * time.Second
	DefaultRetry   = 10 * time.Millisecond
	DefaultTimeout = 2 * time.Second
)

// maxToken bounds every read of the sentinel: a token is a pid, a space, 32
// hex characters and a newline — comfortably under 64 bytes even for an
// implausible pid, so this is generous rather than tight. The sentinel
// sits under paths.Data(), which every gated MCP tool call reads before
// the call it guards ever runs, and whose own threat model
// (internal/consent) is "a directory whose whole threat model is that
// somebody else can write there" — an unbounded read on this exact path
// measured 2.03 GiB peak RSS from a 1 GiB sparse file that cost the
// attacker nothing to create.
const maxToken = 1 << 10

// Acquire takes the lock at path, creating path's directory if needed.
// path is the sentinel file itself (e.g. filepath.Join(dir, "store.lock")),
// never the resource it protects — Acquire never touches that.
//
// The lock is a sentinel file, not flock(2): creating a name that cannot
// already exist behaves identically on every platform rta ships for (Linux and
// macOS), where POSIX file locking does not.
//
// **The lock is held by identity, not by name.** Every operation on the
// sentinel is by content — release removes it only if it still holds this
// call's own token, and a waiter reclaiming a stale lock confirms by identity,
// one waiter at a time, that it is still the one it judged before removing it
// and creating its own (breakStale). Two waiters both finding a crashed
// holder's lock both reclaiming it and both creating their own would mean both
// held it; without the identity check, a holder whose lock had been broken as
// stale would remove its successor's on the way out.
//
// **`stale` is a lease, not a deadline on the work.** A holder renews its
// sentinel while it holds it, so the threshold measures silence rather than
// elapsed time and a caller doing slow work keeps its lock for as long as the
// work takes. The silence is the waiter's own to time, since a stamp is only as
// good as the clock it was read from (watch). `timeout` is the unrelated
// question of how long a *waiter* is willing to queue: reaching it is an honest
// failure — somebody else is working — where breaking in would be a silently
// lost write. A lock that by its date nobody holds is not somebody working, and
// a waiter already watching one stays the few beats it takes to be sure.
func Acquire(path string, stale, retry, timeout time.Duration) (release func(), err error) {
	// 0700, not 0755: a lock lives beside the file it protects, and every
	// file this package guards is rta's own — the data directory, the config
	// directory. When the lock is the first thing to create that directory
	// (the notebook takes its lock before its first save), this line decides
	// the directory's mode for the life of the machine, and it used to decide
	// it wider than paths.EnsureData does.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		if verr := paths.Unwritable(filepath.Dir(path), err); verr != nil {
			return nil, verr
		}
		return nil, fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}
	mine, err := token()
	if err != nil {
		return nil, fmt.Errorf("acquiring lock: %w", err)
	}
	// Counted from the moment the lock is found held and not from the call:
	// until then nobody is queueing, and a caller the machine was slow to run
	// would be out of patience before its first look, too late to see that
	// there is nobody to queue behind.
	var deadline time.Time
	w := watch{lease: stale}
	for {
		// Publish is create-once and reports the contents that ended up
		// there, which is the whole of an acquire: our token back means we
		// created it, anything else names the holder that beat us.
		held, err := atomicfile.Publish(path, mine, 0o600, maxToken)
		if err != nil {
			if verr := paths.Unwritable(filepath.Dir(path), err); verr != nil {
				return nil, verr
			}
			return nil, fmt.Errorf("acquiring lock: %w", err)
		}
		if bytes.Equal(held, mine) {
			beat := renew(path, mine, stale)
			// Given back by an exit taken without the command too
			// (internal/shutdown): a kv write stopped at its passphrase
			// prompt held the store's lock, and left behind it held the
			// next command's write off until the lease ran out, well past
			// that command's own timeout. Releasing twice is safe — the
			// second finds the sentinel no longer holds this call's token.
			giveBack := func() { beat.stop(); releaseLock(path, mine) }
			done := shutdown.OnExit(giveBack)
			return func() { done(); giveBack() }, nil
		}
		info, statErr := os.Stat(path)
		now := time.Now()
		if deadline.IsZero() {
			deadline = now.Add(timeout)
		}
		if statErr == nil {
			w.look(info, now)
		} else {
			w = watch{lease: stale}
		}
		if w.abandoned() {
			// A confirmed-dead lock rta cannot remove is refused immediately
			// rather than retried: nothing about that condition changes
			// between attempts, so looping on it — the bug this replaced —
			// spun at 100% CPU forever.
			if err := breakStale(path, w.seen); err != nil {
				return nil, err
			}
			// One more try at the name, whatever the time: the lock was
			// waited out and this caller is who it was waited out for. Never
			// more than one, since the watch starts over with it and a lock
			// that is somehow still there is seen past the deadline.
			w = watch{lease: stale}
			continue
		}
		if time.Now().After(deadline) && !w.undecided(deadline) {
			return nil, fmt.Errorf("timed out waiting for another call to finish using %s", path)
		}
		time.Sleep(retry)
	}
}

// Failed is the error a caller returns when Acquire did not give it the lock.
//
// A directory rta cannot write comes back as it is (paths.Unwritable): it is
// the same problem whichever command met it, and wrapped in the caller's own
// code and "acquiring the X lock" it was six different errors, none of which
// said whose directory it was. Anything else is the caller's code and its
// sentence, with the cause after it.
func Failed(err error, code, what string) *view.Error {
	if verr := Unwritable(err); verr != nil {
		return verr
	}
	return view.Errorf(code, "%s: %v", what, err)
}

// Unwritable is err as the unwritable-directory error when that is what it is,
// for a caller that returns a plain error and has no code of its own to give
// the rest: it passes this one on as it is and wraps anything else its own way.
func Unwritable(err error) *view.Error {
	var verr *view.Error
	if errors.As(err, &verr) && verr != nil && verr.Code == paths.CodeUnwritable {
		return verr
	}
	return nil
}

func token() ([]byte, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("%d %s\n", os.Getpid(), hex.EncodeToString(nonce))), nil
}

// releaseLock gives the lock up, and only if it is still ours.
//
// A holder whose lock was broken as stale has already been replaced. Removing
// the file by name on the way out would delete its successor's lock and leave
// that successor inside a critical section it believes it has to itself.
func releaseLock(path string, mine []byte) {
	if held, err := atomicfile.ReadCapped(path, maxToken); err != nil || !bytes.Equal(held, mine) {
		return
	}
	_ = os.Remove(path)
}

// beats is how many times a holder restamps its sentinel within one lease.
// While the clock runs evenly a holder has to miss every one of them before a
// waiter is entitled to conclude it is gone, so an ordinary scheduling hiccup
// costs a beat rather than the lock. Where the clock was set the date says
// nothing and the beats a waiter watches for are all there is (quietBeats), so
// there have to be several of them in the time a caller is willing to queue,
// which is less than a lease.
const beats = 10

// beatOf is how often a holder with this lease restamps its sentinel.
func beatOf(lease time.Duration) time.Duration { return max(lease/beats, time.Millisecond) }

// renew starts saying, for as long as this call holds the lock, that the
// holder is still alive.
//
// **A lock is a lease, and the timestamp is what renews it.** Publish stamps
// the sentinel once, when it is created; without this, that one stamp is the
// only thing a waiter ever sees, so it reads "created at T" as "last known
// alive at T" and every holder still working after `stale` looks like a
// corpse. Breaking a live holder's lock puts two callers inside the
// read-modify-write this package exists to serialize, and the later save
// writes a snapshot taken before the earlier one landed — both callers told
// they succeeded, one of the writes simply gone. It is not a slow-machine
// curiosity: the store lock is held across a decrypt, an edit and an encrypt,
// and `rta kv` can stop to ask for a passphrase inside it.
//
// Timer rather than a parked goroutine: locks in this codebase are usually
// held for a few milliseconds and released long before the first beat, and
// that case should cost a timer that never fires rather than a goroutine
// spawned and joined every time a key is written.
//
// What it deliberately does not do is prove the holder is alive by any means
// other than the holder saying so. A process stopped hard enough to miss every
// beat of a lease — SIGSTOP, a pathological pause — is indistinguishable
// from one that died, and after the lease it loses the lock. That is the
// bargain every lease makes, and the lease is generous by comparison with the
// work it covers.
func renew(path string, mine []byte, stale time.Duration) *heartbeat {
	h := &heartbeat{path: path, mine: mine, every: beatOf(stale)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.timer = time.AfterFunc(h.every, h.beat)
	return h
}

type heartbeat struct {
	path  string
	mine  []byte
	every time.Duration

	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
}

// chtimes is os.Chtimes, overridable so a test can make one beat fail — see
// beat.
var chtimes = os.Chtimes

// beat restamps the sentinel and arms the next one — for as long as the
// sentinel is still this call's own lock. A holder that was broken as stale
// has been replaced, and going on stamping the file would hold somebody else's
// lease open on their behalf; a sentinel that is gone has nothing left to
// renew and nothing will bring it back. Those two are the only ends of the
// renewal short of stop.
//
// Every other outcome, a refused stamp included, arms the next beat anyway.
// That is what `beats` has always claimed — a holder has to miss several in a
// row before a waiter may call it dead — and for a while it was not what this did:
// the first beat to fail was the last one ever armed, so one hiccup cost the
// whole lease. A beat is not a syscall that either works or ends the lease: a
// holder doing slow work that froze at its last stamp would have a waiter break
// its lock at `stale` and run the read-modify-write this package exists to
// serialize beside it, and a stamp is one EINTR away from failing.
//
// Re-arming on failure means a lasting condition keeps a timer alive for as
// long as the lock is held; stop takes the mutex and cancels whichever timer
// is armed, so release still ends it.
func (h *heartbeat) beat() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return
	}
	held, err := atomicfile.ReadCapped(h.path, maxToken)
	switch {
	case err == nil && !bytes.Equal(held, h.mine):
		return
	case os.IsNotExist(err):
		return
	case err == nil:
		now := time.Now()
		_ = chtimes(h.path, now, now)
	}
	h.timer = time.AfterFunc(h.every, h.beat)
}

// stop ends the renewal, and does not return while a beat is in flight —
// release removes the file immediately afterwards, and a beat still running
// then would be stamping whatever took the name next.
func (h *heartbeat) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped = true
	if h.timer != nil {
		h.timer.Stop()
	}
}

// flock and remove are the system calls breakStale turns on, overridable so a
// test can have another waiter come in between them, which nothing makes happen
// on demand.
var flock, remove = syscall.Flock, os.Remove

// breakStale reclaims a lock left behind by a process that crashed holding
// it — a holder still working renews its lease (see renew), so a sentinel
// dated outside its lease that a waiter has watched stay so is evidence of
// death rather than of slowness (watch) — and only that lock.
//
// Returns nil once path is no longer this stale lock, or is another waiter's
// to break: whether because this call removed it, or because it discovers along
// the way that somebody else already has or is at it (a concurrent waiter, or
// the holder's own clean release). All are Acquire's ordinary retry case, not
// a problem. A non-nil error means the opposite of "not broken yet": the file
// is confirmed still there and the OS itself is refusing to let it go —
// `chflags uchg` needs only file ownership and no root, and leaves open(2) for
// writing and unlink(2) both returning EPERM forever, so nothing about that
// failure changes on a second attempt, whichever of the two calls below hits it
// first. Acquire refuses immediately on this one rather than retrying it, for a
// condition no number of attempts resolves.
//
// **One waiter at a time.** unlink(2) takes a name, and removes whatever has it
// by then rather than the file that was judged. A crash leaves one lock to every
// caller there is, and with each of them checking it and then removing it by
// name, the second removed the lock the first had just put in its place, and
// both were inside. So the check and the removal are made holding an flock(2) on
// the dead sentinel itself: the name is still on that file, and no other waiter
// can take it off, or it has moved on, and what it is on now is left alone. The
// kernel gives the flock back when the breaker dies as well, so nothing has to
// be reclaimed in its turn and no file is left behind. It is never waited for:
// where another waiter has it there is nothing left to break here.
//
// The lock itself is still no flock(2), for the reason Acquire gives. A
// filesystem that has none only puts two breakers side by side again, where it
// would have let two callers hold the lock, and that is better than a lock
// nobody ever breaks. Opened for writing, though nothing is written, since NFS
// gives an exclusive one to no other descriptor.
//
// path is not moved aside to be looked at, either. Gone for as long as that
// takes, it is a name at which any waiter — including one in another process —
// legitimately Publishes a lock of its own, beside the holder's if the holder
// turns out to be alive.
//
// Two conditions gate the removal, and both are needed (unmoved). SameFile
// catches the file having been replaced outright since the stat that judged it
// stale. A matching identity alone is not enough, though: Chtimes, which is all
// a heartbeat ever does (see renew), never changes a file's identity, only its
// timestamp, so a holder that is very much alive and simply renewed in the
// narrow window since it was judged would pass the identity check and still lose
// its lock. The mtime comparison is what catches that — judged is a snapshot
// from before this call even started, and any other mtime is proof a renewal
// landed in between, whatever the identity says. Any other, and not a later one:
// where the clock was set back, a renewal to the present is earlier than the
// stamp it replaces. Passing both also says that the file opened here is the
// one judged, since a name never goes back to a file it has left.
//
// What is left is a holder that was judged dead and is not. Between the check
// and the os.Remove call after it, two bare syscalls with no I/O between them,
// its renewal is not seen, nor is its release with another caller's lock behind
// it. That is narrow enough, on top of already having missed beats in a row, to
// be the same kind of bargain renew's own doc comment already makes about a
// pathologically paused holder — not eliminated, but too small to have every
// renewal and release take the flock too.
func breakStale(path string, judged os.FileInfo) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		// Permission-denied is not "gone" — chflags uchg (or an ACL) refuses
		// this the same way it refuses unlink(2) below, and the file is still
		// sitting at path the whole time. Every other failure is ENOENT, the
		// holder having released it or another waiter being ahead of us, or
		// passes: both the ordinary retry case.
		if os.IsPermission(err) {
			return fmt.Errorf("nobody holds the lock %s, last renewed %s, and it cannot be broken: %w",
				path, format.When(judged.ModTime()), err)
		}
		return nil
	}
	defer func() { _ = f.Close() }()
	if errors.Is(flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		return nil
	}
	if now, err := os.Stat(path); err != nil || !unmoved(judged, now) {
		return nil //nolint:nilerr // gone, replaced, or renewed since judged: leaving path exactly as it is is the answer, not a failure
	}
	if err := remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("nobody holds the lock %s, last renewed %s, and it cannot be removed: %w",
			path, format.When(judged.ModTime()), err)
	}
	return nil
}
