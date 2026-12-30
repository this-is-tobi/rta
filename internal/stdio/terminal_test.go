package stdio

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// askedEnv makes the test binary the process that is asked (TestMain).
const askedEnv = "STDIO_TEST_ASKED"

// TestMain runs askedProcess in place of the tests in the child atATerminal starts, since
// which terminal a process belongs to is settled as it is started.
func TestMain(m *testing.M) {
	if how := os.Getenv(askedEnv); how != "" {
		askedProcess(how)
		return
	}
	os.Exit(m.Run())
}

// askedProcess reads standard input to its end, says whether somebody can be asked, and, if
// so, asks for a secret. For "left" it exits inside the prompt, saying whether what is typed
// shows before the terminal is given back and after. For "drawable" it asks nothing, and
// says whether the terminal is its own to draw on as it finds it, and with the echo off.
func askedProcess(how string) {
	if how == "drawable" {
		found := Drawable()
		if mode, err := unix.IoctlGetTermios(2, ioctlGetTermios); err == nil && found {
			mode.Lflag &^= unix.ECHO
			_ = unix.IoctlSetTermios(2, ioctlSetTermios, mode)
		}
		fmt.Printf("found %v echo off %v\n", found, Drawable())
		return
	}
	piped, _ := io.ReadAll(Real())
	fmt.Printf("piped %q own %v\n", piped, OwnTerminal())
	if !OwnTerminal() {
		return
	}
	if how == "left" {
		readPassword = func(fd int) ([]byte, error) {
			_, _, err := readTerminal(fd, true, func() {
				fmt.Printf("shows %v\n", shows(fd))
				GiveBack()
				fmt.Printf("shows %v\n", shows(fd))
				os.Exit(0)
			})
			return nil, err
		}
	}
	secret, err := ReadSecret("Passphrase: ")
	fmt.Printf("typed %q %v\n", secret, err)
}

func shows(fd int) bool {
	s, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	return err == nil && s.Lflag&(unix.ECHO|unix.ICANON) == unix.ECHO|unix.ICANON
}

// atATerminal starts askedProcess with value piped into it, its standard error on p and,
// where owned, p as the terminal it belongs to; types answer once it is being asked, and
// returns what it wrote on standard output and what the terminal showed.
//
// The terminal is read all along: on macOS the exit of the process a terminal belongs to
// waits for what it wrote there to be taken.
func (p *ptyTerminal) atATerminal(how, value, answer string, owned bool) (said, shown string) {
	p.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		p.t.Fatal(err)
	}
	tty := os.NewFile(uintptr(mustDup(p.t, p.terminal)), "terminal")
	defer func() { _ = tty.Close() }()
	var out bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), askedEnv+"="+how)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(value), &out, tty
	// Its standard error is the terminal it is given for its own: descriptor 2.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: owned, Ctty: 2}
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	reading := make(chan struct{})
	p.reading = reading
	go func() { _ = cmd.Wait(); close(reading) }()
	if answer != "" {
		p.await("echo and the line discipline off", func(s *unix.Termios) bool {
			return s.Lflag&(unix.ICANON|unix.ECHO) == 0
		})
		p.write(answer)
	}
	var screen strings.Builder
	for deadline := time.After(20 * time.Second); ; {
		screen.WriteString(p.echoed())
		select {
		case <-reading:
			screen.WriteString(p.echoed())
			return out.String(), screen.String()
		case <-deadline:
			_ = cmd.Process.Kill()
			p.t.Fatalf("the process did not end; the terminal showed %q", screen.String())
		case <-time.After(time.Millisecond):
		}
	}
}

func mustDup(t *testing.T, fd int) int {
	t.Helper()
	dup, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	return dup
}

// Behind a pipe, a secret is asked for at the terminal the process belongs to, and what
// is on the pipe is left to whoever reads it.
func TestASecretIsAskedForAtTheProcessesOwnTerminal(t *testing.T) {
	p := newTerminal(t)
	said, shown := p.atATerminal("answered", "from the pipe", "hunter2\n", true)
	if want := "piped \"from the pipe\" own true\ntyped \"hunter2\" <nil>\n"; said != want {
		t.Errorf("the process said %q, want %q", said, want)
	}
	if shown != "Passphrase: \r\n" {
		t.Errorf("the terminal showed %q, want the question and nothing of the answer", shown)
	}
}

// A terminal that is only where standard error goes is somebody else's to answer at.
func TestATerminalThatIsNotTheProcessesOwnIsNotAskedAt(t *testing.T) {
	p := newTerminal(t)
	if said, _ := p.atATerminal("answered", "", "", false); said != "piped \"\" own false\n" {
		t.Errorf("the process said %q, want that nobody can be asked", said)
	}
}

// Nothing is drawn over a program that asks for a secret at the terminal by its name, nor
// on a terminal that this process is not in the foreground of.
func TestATerminalIsDrawnOnWhileNobodyAsksForASecretThere(t *testing.T) {
	for owned, want := range map[bool]string{true: "found true echo off false\n", false: "found false echo off false\n"} {
		if said, _ := newTerminal(t).atATerminal("drawable", "", "", owned); said != want {
			t.Errorf("a terminal of its own %v: the process said %q, want %q", owned, said, want)
		}
	}
}

// An exit that does not wait for the answer leaves the terminal as the prompt found it,
// though it is not the one on standard input.
func TestAnExitInsideAPromptGivesTheTerminalBack(t *testing.T) {
	p := newTerminal(t)
	said, _ := p.atATerminal("left", "", "hunter2\n", true)
	if want := "piped \"\" own true\nshows false\nshows true\n"; said != want {
		t.Errorf("the process said %q, want %q", said, want)
	}
}
