// Package editor opens a file in the editor a person has chosen, and waits.
//
// A package of its own because three things open one — a stored value, the
// config file and a text box of the TUI — and what they have to get right is the
// same and easy to get subtly wrong: which variable names the editor, that it is split and never
// handed to a shell, and that the terminal is the editor's while it runs.
package editor

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"

	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
)

// Command is the editor to run, and with what: $VISUAL, then $EDITOR, then vi.
//
// $EDITOR routinely carries flags — "code --wait", "emacsclient -nw",
// "subl -w" — so the value is split rather than treated as a program name.
// Split rather than handed to a shell, deliberately: somebody's $EDITOR is not
// a script to expand $, ` and ; out of on their behalf.
//
// vi, not nano: POSIX requires it, so it is the one editor that is certainly
// installed, and refusing to run until somebody exports a variable is a worse
// answer than an unfamiliar editor.
func Command() []string {
	for _, env := range []string{"VISUAL", "EDITOR"} {
		if fields := strings.Fields(os.Getenv(env)); len(fields) > 0 {
			return fields
		}
	}
	return []string{"vi"}
}

// ErrStopped is why no editor was opened, or not for longer than it took to start: rta was
// asked to stop, and an editor that opens after that waits for somebody who has left, with rta
// waiting for it and the text on the disk.
var ErrStopped = errors.New("rta was asked to stop")

// Run starts argv on path with the terminal and waits for it to end.
func Run(argv []string, path string) error {
	// The key an editor binds to interrupt — emacs's C-g — sends SIGINT to the
	// whole foreground group, rta included, and the editor is being used, not
	// asking rta to stop. Lent here, around Start, so a test standing in for the
	// editor still runs inside the lend it is held to: kv kept its own launcher
	// for exactly that, lending at its call site, and the two copies drifted.
	defer shutdown.LendTerminal()()
	// Once the terminal is lent, and not before. A stop is marked first, and what has the
	// terminal is told of it after that (internal/app's signal handling), so of one that comes
	// now either the mark is seen here or the editor is there to be told.
	if shutdown.Asked() {
		return ErrStopped
	}
	return Start(argv, path)
}

// shmDir is Linux's RAM-backed temporary filesystem. A secret written there
// is never handed to a block device, so no amount of undeleting or reading
// raw sectors afterwards recovers it — which is the only mitigation that
// actually works, since overwriting a file before removing it proves nothing
// on a copy-on-write or journalling filesystem. pass prefers it for the same
// reason. macOS has no equivalent; its per-user $TMPDIR is already mode 0700,
// which is the next best thing.
const shmDir = "/dev/shm"

// private is what PrivateDir made and nobody has removed yet, and scrubbed whether an exit is
// under way that did (Scrub).
var (
	mu       sync.Mutex
	private  = map[string]bool{}
	scrubbed bool
)

// PrivateDir makes a directory only this user can enter, preferring one that
// never reaches a disk, named prefix and what makes it new, and returns what
// removes it. The caller defers that, and an exit that does not wait for the
// caller removes it as well (Scrub).
//
// A directory rather than a bare temporary file, because editors do not write
// only the file you named: vim leaves .swp and ~ files, emacs leaves #autosave#
// files, and each is a full copy of the plaintext sitting wherever the edited
// file was. Removing the directory removes all of them without having to know
// what any particular editor is called.
func PrivateDir(prefix string) (dir string, remove func(), err error) {
	mu.Lock()
	defer mu.Unlock()
	if scrubbed {
		return "", nil, ErrStopped
	}
	if fi, statErr := os.Stat(shmDir); statErr == nil && fi.IsDir() {
		dir, err = os.MkdirTemp(shmDir, prefix)
		// Present but not writable — a container with a read-only /dev/shm,
		// say. The ordinary temporary directory is still mode 0700 per user.
	}
	if dir == "" {
		if dir, err = os.MkdirTemp("", prefix); err != nil {
			return "", nil, err
		}
	}
	private[dir] = true
	return dir, func() {
		mu.Lock()
		defer mu.Unlock()
		discard(dir)
		delete(private, dir)
	}, nil
}

// Scrub removes the private directories that are still there, whatever is open in them, and has
// no new one made: for an exit that waits for no editor, a second signal's among them. What is
// typed after it is lost, as it is when rta is gone, and the text does not stay behind for
// whoever looks next.
func Scrub() {
	mu.Lock()
	defer mu.Unlock()
	scrubbed = true
	for dir := range private {
		discard(dir)
	}
}

// removeAll is os.RemoveAll, a var so a test can have a file arrive in the middle of it.
var removeAll = os.RemoveAll

// discard removes a private directory under another name, so that an editor which still runs has
// nothing there to write into: a file that is made while the directory is being emptied keeps it
// where it is. One that was being opened as the name went arrives all the same, so an attempt
// that fails is made again, a few times over.
func discard(dir string) {
	away := dir + ".gone"
	if os.Rename(dir, away) != nil {
		away = dir
	}
	for tries := 0; tries < 10 && removeAll(away) != nil; tries++ {
	}
}

// Start runs argv on path and waits. A var so a test, which has neither a
// terminal to hand over nor an editor to hand it to, can stand in for a person.
var Start = func(argv []string, path string) error {
	cmd := exec.Command(argv[0], append(argv[1:], path)...)
	// The editor gets the terminal, whole. Anything less and a full-screen
	// editor draws into a pipe.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdio.Real(), os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	if shutdown.Asked() {
		// Asked while it was being started: a hang-up that was passed on by then found no
		// editor to end. Nothing can have been typed yet.
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		return ErrStopped
	}
	return cmd.Wait()
}
