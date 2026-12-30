package stdio

import (
	"os"
	"sync/atomic"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// OwnTerminal reports whether a person can be asked at the terminal this process
// belongs to although standard input is something else, a pipe they typed the command
// behind: standard error is that terminal, so they see the question, and this process is
// in its foreground, so they can answer it.
//
// It says a person could be asked, not that they should be. What starts a program with a
// pipe of its own on standard input and leaves it the terminal for standard error — an AI
// client starting a server — is in that terminal's foreground too, drawing on it and
// reading its keys, and a question there would be drawn over it and answered with what was
// typed for it. So a caller asks this only where the pipe is known to be the person's.
func OwnTerminal() bool {
	return term.IsTerminal(int(os.Stderr.Fd())) && Foreground(int(os.Stderr.Fd()))
}

// Terminal is the terminal a person is asked at, and what lets go of it: the real standard
// input when that is one, else the terminal this process belongs to, opened by its name
// (OwnTerminal). With neither it is the real standard input after all, whose read as a
// terminal then fails as it always has.
func Terminal() (in *os.File, done func()) {
	in = Real()
	if term.IsTerminal(int(in.Fd())) || !OwnTerminal() {
		return in, func() {}
	}
	// Opened here rather than by os.OpenFile, which has the runtime poll it: the prompt
	// reads the descriptor directly (terminalReader).
	fd, err := unix.Open("/dev/tty", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return in, func() {}
	}
	tty := os.NewFile(uintptr(fd), "/dev/tty")
	return tty, func() { _ = tty.Close() }
}

// Foreground reports whether this process's group is the one the terminal on fd is
// talking to, which only the terminal the process belongs to answers.
func Foreground(fd int) bool {
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}

// Drawable reports whether the terminal on standard error is this program's to draw on: the
// program is in its foreground, and nobody is asking for a secret there. A secret is asked
// for with the echo off, by a credential helper of kubectl's as by rta, and the helper goes to
// the terminal by its name, past every stream it was given.
func Drawable() bool {
	fd := int(os.Stderr.Fd())
	if !Foreground(fd) {
		return false
	}
	mode, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	return err == nil && mode.Lflag&unix.ECHO != 0
}

// QuestionSize is the size of the terminal a person is asked at, which is standard error's:
// the question is written there, whatever the answer goes to. rows is 0 where the terminal
// does not say, and cols then the eighty that a terminal is taken to have.
func QuestionSize() (cols, rows int) {
	cols, rows, err := term.GetSize(int(os.Stderr.Fd()))
	if err != nil || cols <= 0 || rows <= 0 {
		return unsaidWidth, 0
	}
	return cols, rows
}

const unsaidWidth = 80

// taken is a terminal a prompt has set for itself, and how it found it.
type taken struct {
	fd    int
	found *unix.Termios
}

// open is the terminal of the prompt that is waiting, nil while none is.
var open atomic.Pointer[taken]

// GiveBack puts the terminal of a prompt that is still waiting back as the prompt found
// it, for an exit that does not wait for the answer. The prompt does it itself when it
// returns; an exit inside it left the shell after it typing blind.
//
// Only in the foreground: a process in the background that sets a terminal's mode is
// stopped by SIGTTOU rather than exiting, and the mode is the foreground job's by then.
func GiveBack() {
	if t := open.Load(); t != nil && Foreground(t.fd) {
		_ = unix.IoctlSetTermios(t.fd, ioctlSetTermios, t.found)
	}
}
