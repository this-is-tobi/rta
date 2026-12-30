// Package atomicfile makes a file appear whole or not at all — a reader never
// sees a half-written one, and a crash never leaves one behind.
//
// Two operations, because rta needs two guarantees. Write replaces contents:
// the path holds the old bytes or the new ones. Publish creates them once:
// the path does not exist, or it holds everything the first writer put there,
// and a second writer is told it lost rather than overwriting.
//
// A file that only grows has neither: its lines are written in place, and what
// a line there is owed is that one cut short costs itself and not the next
// (AppendLine).
//
// Five places in rta persist state a user would be upset to lose — the
// note store, the encrypted kv store, the grant file, /etc/hosts and
// friends, and the config file — and four of them had grown their own copy of
// this same twelve lines. The fifth, config, had not: it used os.WriteFile,
// which truncates the target and then writes, and it is on the hottest write
// path in the program. Every `[`, `]` or `H` in the dashboard re-reads the
// config and writes it straight back, so the one file written on a keystroke
// was the one file that could be left truncated.
package atomicfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/this-is-tobi/rta/internal/shutdown"
)

// ReadCapped reads a file rta wrote, refusing one larger than rta writes.
//
// **This is the read half of the same problem Write solves, and it was
// missing for as long as Write has existed.** These files sit under
// paths.Data(), a directory whose threat model internal/consent states
// plainly: "a directory whose whole threat model is that somebody else can
// write there". Write makes rta's own writes whole; nothing made rta's own
// *reads* survive a file rta did not write. An unbounded os.ReadFile on a
// path a lower-trust process can replace is a way to take the operator's
// terminal — or the server that reads this before every gated call — out with
// a single large write, no seal forgery required, because the read happens
// long before anything checks the seal.
//
// Read through a limit of max+1 rather than after a Stat: a Stat is a
// separate syscall from the read, so the file can grow between them, and the
// check would be on a size that is no longer the size. Reading one byte past
// the limit and refusing on that byte cannot be raced — the bytes counted are
// the bytes taken.
//
// The cap belongs to the caller because only the caller knows what its own
// format writes. Size it as "larger than anything rta would ever put here",
// not as "as small as possible": the point is to refuse a file that is
// evidence of tampering, not to police a format that grew a field.
//
// And what is read costs what the file holds, never what the cap allows. The
// read went into a buffer of max+1 made up front, so a cap sized generously,
// as it should be, was a cost every read paid: a dozen files of a few
// kilobytes read at once under a 16 MiB cap, as a run reads one per installed
// plugin, took 2 ms and up to 57 MB of memory, against 0.3 ms and 6 MB read
// as they are now. And the slice handed back kept the whole buffer alive for
// as long as its caller held it.
func ReadCapped(path string, max int) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		return nil, fmt.Errorf("%s is larger than anything rta writes there (over %d bytes)", path, max)
	}
	return data, nil
}

// ErrNotRegular is the refusal of a path that names something other than a
// regular file, wrapped in the *fs.PathError that names the path.
var ErrNotRegular = errors.New("is not a regular file")

// openRegular opens path to read, if it names a regular file, and never waits
// for one that does not.
//
// **A named pipe put where a state file goes held every read of it for good.**
// The files read here sit in a directory something other than rta can write
// to, which is why ReadCapped bounds what it takes from them, and a bound on
// the size does nothing for an open that does not return: open(2) on a FIFO
// waits for a writer, no context reaches into a syscall, and each read pinned
// an OS thread, until the runtime aborted the process at its ten-thousandth.
// The name that mattered is the lock list, which is read before every call an
// agent makes and is not there on a machine with no locks, so it can be
// created by something that could not replace a file that was: with a pipe at
// it, no call was answered, the free reads among them. Opened without
// waiting, and refused unless it is a regular file, as the paths a caller names
// are (builtin/internal/pathin).
func openRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	return f, nil
}

// Open is how a file rta wrote is opened to read where ReadCapped's bound on
// its size does not fit: a segment of the record, read a line at a time.
// Opened as openRegular opens it.
func Open(path string) (*os.File, error) { return openRegular(path) }

// ReadFile is os.ReadFile for a file rta wrote, opened as openRegular opens
// it: for the stores and lists whose size is their own business.
func ReadFile(path string) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// OpenAppend opens path to append to, creating it, if it is or becomes a
// regular file, and never waits for a reader of one that is not: the same
// open(2) that waits for a writer on the read side waits for a reader here,
// and a record that is a pipe is a record read by whoever opened the other end.
//
// Opened to read as well, which is how AppendLine sees where the file ends.
func OpenAppend(path string, perm fs.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR|syscall.O_NONBLOCK, perm)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "append", Path: path, Err: ErrNotRegular}
	}
	if err != nil {
		cerr := f.Close()
		return nil, errors.Join(err, cerr)
	}
	return f, nil
}

// AppendLine adds line, given without its newline, to the end of the file at
// path, creating it at perm.
//
// **A line that was cut short has no newline, and the next one was written on
// the end of it.** A full disk stops a write in the middle, and so does a
// writer killed inside it, and the two halves then read as one line that is
// neither: one failed write lost two lines, and the second belonged to a call
// that had been told its line was written. So a file that does not end in a
// newline is given one first. The cut line stays, a line on its own that a
// reader passes over or counts.
//
// In the one write that carries the line, and not in a write before it: two
// writers with no lock between them, which is how internal/activity appends,
// have only the single write to rely on, which the kernel does not interleave
// with another. They can both find the same cut line, or one can look while the
// other's bytes are landing, and each then starts with a newline of its own.
// That leaves a blank line, so a file written through here is one whose readers
// skip those.
//
// What it cannot do without a lock is see a line cut after it looked: a disk
// that fills in one writer's line, between another's look and its write, still
// takes both.
func AppendLine(path string, line []byte, perm fs.FileMode) error {
	f, err := OpenAppend(path, perm)
	if err != nil {
		return err
	}
	out := make([]byte, 0, len(line)+2)
	if !endsWhole(f) {
		out = append(out, '\n')
	}
	out = append(append(out, line...), '\n')
	_, werr := f.Write(out)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// endsWhole reports whether a line written at the end of f would be on a line
// of its own: the file is empty, or ends in a newline. An end that cannot be
// read is taken for a cut one, since a blank line costs a reader nothing and a
// line joined to another costs both.
func endsWhole(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	if info.Size() == 0 {
		return true
	}
	var last [1]byte
	_, err = f.ReadAt(last[:], info.Size()-1)
	return err == nil && last[0] == '\n'
}

// rename is os.Rename, overridable so a test can hold a write between its
// temporary file and its rename (internal/shutdown).
var rename = os.Rename

// link is os.Link, overridable so a test can make a publish fail for a reason
// of the filesystem's own rather than for a race — see Publish.
var link = os.Link

// WriteFrom is Write for a stream: the same temporary-file-then-rename in
// the target's own directory, the same enforced perm, without holding the
// whole payload in memory. A release binary can be a hundred megabytes, and
// buffering one to place it is the wrong shape for a file that is already a
// stream on the way in.
//
// The exit is held off for the close, the chmod and the rename, and not while
// the stream arrives (internal/shutdown). A stream takes as long as whatever
// feeds it — a slow disk, a pipe, a download — and held across the copy, a
// forced exit would wait out a transfer somebody had pressed ^C to stop. An
// exit taken during the copy removes the temporary file instead, as the write
// would have on its way out; the target is untouched either way.
func WriteFrom(path string, r io.Reader, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	// Held while the temporary file is made and its removal registered, so
	// that no exit falls between the two and leaves it behind. Unregistered
	// only after the write's own removal has run, for the same reason.
	release := shutdown.Hold()
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		release()
		return fmt.Errorf("creating a temporary file in %s: %w", dir, err)
	}
	defer shutdown.OnExit(func() { _ = os.Remove(tmp.Name()) })()
	defer os.Remove(tmp.Name())
	release()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	defer shutdown.Hold()()
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmp.Name(), err)
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", tmp.Name(), err)
	}
	if err := rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

// Write replaces path with data, atomically, at exactly perm.
//
// The temporary file is created in the target's own directory rather than in
// TMPDIR, because rename is only atomic within a filesystem — across one it
// degrades to a copy, which is the torn write this exists to prevent.
//
// perm is enforced rather than merely requested: it is applied with Chmod, so
// no umask can widen a file rta declared 0600 or narrow one it declared 0644.
// os.WriteFile could not promise either — its mode argument applies only when
// the file is created, so a rewrite silently keeps whatever mode the path
// already had. A caller that *wants* to keep an existing file's mode stats it
// first and passes what it found, which is worth deciding visibly at the call
// site rather than by default here: /etc/hosts and config.yaml want that,
// grants and the kv store emphatically do not.
//
// The chmod happens before the rename, which costs nothing and closes the
// only window there could be. It is a narrow claim: CreateTemp already makes
// the file 0600, so a caller asking for 0600 was never exposed either way —
// what the ordering guarantees is that a mode is never *widened* on a path
// anything else can already open by name.
func Write(path string, data []byte, perm fs.FileMode) error {
	// Held from the temporary file to the rename, so a process that has
	// decided to exit lets the write finish first (internal/shutdown): the
	// target is whole either way, and what an exit in between left was the
	// temporary copy — of the grant file, of the encrypted store — beside it.
	defer shutdown.Hold()()
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("creating a temporary file in %s: %w", dir, err)
	}
	// A no-op once the rename succeeds, and the cleanup on every path that
	// does not — including the panic of a caller further up.
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmp.Name(), err)
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", tmp.Name(), err)
	}
	if err := rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

// Nothing here calls Sync, and that is measured rather than assumed.
//
// The guarantee on offer is against a *process* dying — the crash that
// actually happens — and rename gives that whole: a reader sees the old file
// or the new one, and a writer that dies leaves its temporary file behind for
// the deferred Remove or, failing that, for the next run. Surviving a power
// loss needs an fsync before the rename, and on macOS os.File.Sync is
// F_FULLFSYNC, which asks the drive to flush its cache: the write above goes
// from ~0.21ms to ~5.3ms, a 26x cost (bench_test.go), on the path a dashboard
// keystroke takes — config.Write on every `[`, `]` and `H` — and on the path
// every gated MCP call takes twice, the grant lock acquired and released. A
// version of this package did sync, until that was measured.
//
// So it is not here, deliberately and at the cost of a power-loss window that
// the five hand-rolled implementations this package replaced all had too. A
// caller whose file is genuinely irreplaceable and rarely written can sync it
// itself; none currently need to.

// Publish creates path holding data, exactly once, and returns whatever ended
// up there: data when this call created the file, the existing contents when
// another writer got there first. It never overwrites.
//
// This is the discipline a key file needs and Write cannot give it. Write is
// last-writer-wins, and a second key silently replacing the first invalidates
// every seal made with the first — so the loser of the race has to be told it
// lost and adopt the winner's key rather than its own.
//
// The mechanism is Link rather than O_EXCL, and the difference is not
// academic: it was caught by a test on its second run. O_EXCL creates the file
// *before* anything is written to it, so a process losing that race opens a
// real, empty file and reads nothing — the "no key here" answer, from a path
// that has a perfectly good key on its way. Link publishes a fully-written
// inode under a name that cannot already exist, so the only two states a
// reader can observe are absent and complete. Not Rename, which would
// cheerfully overwrite the winner and leave two processes disagreeing about
// which key is in force.
//
// Callers validate what comes back. Publish is byte-agnostic and will hand
// back a two-byte file that some earlier, less careful writer left behind.
//
// max bounds the read this function falls back to when Link loses the
// race and it has to hand back whatever the winner published instead — see
// ReadCapped, which it uses for exactly the reason ReadCapped exists: path
// sits under paths.Data(), and a caller that lost the race is reading a
// file it did not write.
func Publish(path string, data []byte, perm fs.FileMode, max int) ([]byte, error) {
	defer shutdown.Hold()()
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("creating a temporary file in %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return nil, fmt.Errorf("setting permissions on %s: %w", tmp.Name(), err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return nil, fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("closing %s: %w", tmp.Name(), err)
	}
	// Retried only while the path is observed absent — see below. Bounded
	// because each retry needs another process to complete an entire
	// create-and-remove inside the two syscalls between this Link and the
	// Read after it; needing that many in a row is not contention, it is
	// something wrong, and spinning on it forever would hide that.
	for range 10 {
		lerr := link(tmp.Name(), path)
		if lerr == nil {
			return data, nil
		}
		// Somebody else got there first, or something was already there —
		// but only a regular file gets read as though it were that: Link
		// only ever creates a regular file at path, so anything else found
		// there (a symlink above all — planted, left over from a restore,
		// or simply a dangling one somebody's dotfile tool cleans up badly)
		// is not a prior publication and must not be treated as one.
		// os.ReadFile follows symlinks, so an unchecked call here would hand
		// back whatever file the symlink resolves to — as though it were
		// this path's own, whole, validated contents — or, for a dangling
		// link, fail with ENOENT and fall into the "go round again" retry
		// below every time, spinning to the same false "gave up" error a
		// genuinely contended publish would give. Lstat, which does not
		// follow, is what tells the two apart before either can happen.
		info, serr := os.Lstat(path)
		if serr != nil {
			if !os.IsNotExist(serr) {
				return nil, fmt.Errorf("checking %s: %w", path, serr)
			}
			// Link failed and nothing is at the path, so nothing ever
			// occupied it. Unless Link's own complaint was "the name is
			// taken", this is not contention and no number of retries turns
			// it into a publication: a filesystem with no hard links (exFAT,
			// some network mounts) reached the retry-exhaustion message below
			// instead, which told the operator about a race against a process
			// that does not exist rather than about the disk their data
			// directory is on. fs.ErrExist is what Link's EEXIST answers to.
			if !errors.Is(lerr, fs.ErrExist) {
				return nil, fmt.Errorf("publishing %s: %w", path, lerr)
			}
			// Gone already — same "go round again" as a Read that races the
			// same gap; fall through to the retry below.
		} else if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("publishing %s: refusing a symlink where a published file belongs", path)
		} else if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("publishing %s: refusing a non-regular file where a published file belongs", path)
		} else if existing, rerr := ReadCapped(path, max); rerr == nil {
			return existing, nil
		} else if !os.IsNotExist(rerr) {
			return nil, fmt.Errorf("reading %s: %w", path, rerr)
		}
		// It existed for the Link and was gone for the Read. Nothing ended up
		// there, so neither answer is available yet and the postcondition is
		// still reachable: go round again.
		//
		// This is the shape a lock file has and a key file does not. A key is
		// written once and never removed, so its Publish never sees this; the
		// grant lock is created and released constantly, and treating a
		// released lock as a failure to publish made every contended acquire
		// an error instead of a retry.
	}
	return nil, fmt.Errorf("publishing %s: gave up after repeatedly losing and re-losing the race", path)
}

// NameFor is the name of the file that entry is, or is the unfinished write of: a write
// goes to a temporary file beside its target, which a crash leaves there.
//
// It is for whoever clears a directory of the files it wrote there. Told by age alone, all
// that is old goes: the directory can be a link to another place, and what is in that place
// is somebody's own.
func NameFor(entry string) string {
	base, temporary := strings.CutSuffix(entry, ".tmp")
	if i := strings.LastIndexByte(base, '-'); temporary && i > 0 && base[0] == '.' {
		return base[1:i]
	}
	return entry
}
