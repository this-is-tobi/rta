package editor

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/shutdown"
)

func TestTheEditorIsVisualThenEditorThenVi(t *testing.T) {
	for _, c := range []struct {
		visual, editor string
		want           []string
	}{
		{"", "", []string{"vi"}},
		{"", "nano", []string{"nano"}},
		{"code --wait", "nano", []string{"code", "--wait"}},
		{"  ", "emacsclient -nw", []string{"emacsclient", "-nw"}},
	} {
		t.Setenv("VISUAL", c.visual)
		t.Setenv("EDITOR", c.editor)
		if got := Command(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("VISUAL=%q EDITOR=%q: %v, want %v", c.visual, c.editor, got, c.want)
		}
	}
}

// An editor is split into words and never expanded: $(…) in a variable is text.
func TestTheEditorIsNeverHandedToAShell(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "vim; touch pwned $(id)")
	got := Command()
	if got[0] != "vim;" || len(got) != 4 {
		t.Errorf("Command = %v", got)
	}
}

func TestAPrivateDirectoryIsThisUsersAlone(t *testing.T) {
	first, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	at, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	if !at.IsDir() || at.Mode().Perm() != 0o700 || !strings.HasPrefix(filepath.Base(first), "rta-test-") {
		t.Errorf("%s is %v, want a directory of mode 0700", first, at.Mode())
	}
	second, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	if first == second {
		t.Errorf("both are %s", first)
	}
}

// The terminal is the editor's by the time the stop is looked for: a stop after that finds an
// editor to tell, and one before it is seen here.
func TestNoEditorIsOpenedOnceRtaWasAskedToStop(t *testing.T) {
	was := Start
	t.Cleanup(func() { Start = was })
	opened := 0
	Start = func([]string, string) error {
		opened++
		if !shutdown.TerminalLent() {
			t.Error("opened without the terminal")
		}
		return nil
	}
	if err := Run([]string{"vi"}, "x"); err != nil || opened != 1 {
		t.Fatalf("opened %d times, with %v", opened, err)
	}
	defer shutdown.Ask()()
	if err := Run([]string{"vi"}, "x"); !errors.Is(err, ErrStopped) || opened != 1 {
		t.Errorf("after the stop: opened %d times, with %v, want none and %v", opened-1, err, ErrStopped)
	}
	if shutdown.TerminalLent() {
		t.Error("the terminal is still lent")
	}
}

// A stop that comes while the editor is being started was told to nobody.
func TestAnEditorThatStartsAsRtaIsAskedToStopIsEnded(t *testing.T) {
	defer shutdown.Ask()()
	began := time.Now()
	if err := Start([]string{"sleep"}, "60"); !errors.Is(err, ErrStopped) {
		t.Errorf("answered %v, want %v", err, ErrStopped)
	}
	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("it was waited for, %s", took)
	}
}

func TestAnEditorIsWaitedFor(t *testing.T) {
	at := filepath.Join(t.TempDir(), "at")
	if err := Start([]string{"sh", "-c", `sleep 0.2; echo left > "$0"`}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(at); err != nil {
		t.Errorf("it was not: %v", err)
	}
	if err := Start([]string{"false"}, at); err == nil || errors.Is(err, ErrStopped) {
		t.Errorf("one that failed answered %v", err)
	}
	if err := Start([]string{filepath.Join(t.TempDir(), "none")}, at); err == nil || errors.Is(err, ErrStopped) {
		t.Errorf("one that is not there answered %v", err)
	}
}

// An exit that waits for no editor takes the text with it, and what was about to be written.
func TestAnExitLeavesNoPrivateDirectoryAndHasNoneMade(t *testing.T) {
	t.Cleanup(func() { scrubbed = false })
	removed, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	remove()
	if err := os.Mkdir(removed, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(removed) })
	open, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(open, "token"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The name that it is removed under can be somebody else's by now: the folder that Linux
	// keeps these in is everybody's.
	taken := filepath.Join(open+".gone", "x")
	if err := os.MkdirAll(taken, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(taken)) })
	Scrub()
	if _, err := os.Stat(open); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is still there: %v", open, err)
	}
	if _, err := os.Stat(taken); err != nil {
		t.Errorf("what is not rta's is gone: %v", err)
	}
	if _, err := os.Stat(removed); err != nil {
		t.Errorf("one that was given back is nobody's any more, and somebody else's now: %v", err)
	}
	remove()
	if dir, _, err := PrivateDir("rta-test-"); !errors.Is(err, ErrStopped) || dir != "" {
		t.Errorf("made %q after that, with %v", dir, err)
	}
}

// An editor that nobody waits for may be writing just then. A file that it makes while the
// directory is being emptied keeps that where it is, with the text in it.
func TestAnExitTakesThePrivateDirectoryFromUnderAnEditorThatWrites(t *testing.T) {
	t.Cleanup(func() { scrubbed = false })
	for range 20 {
		scrubbed = false
		dir, remove, err := PrivateDir("rta-test-")
		if err != nil {
			t.Fatal(err)
		}
		var closed atomic.Bool
		writing, ended := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(ended)
			for n := 0; !closed.Load(); n++ {
				if os.WriteFile(filepath.Join(dir, strconv.Itoa(n)), []byte("x"), 0o600) != nil {
					return
				}
				if n == 10 {
					close(writing)
				}
			}
		}()
		<-writing
		Scrub()
		left, _ := filepath.Glob(dir + "*")
		closed.Store(true)
		<-ended
		remove()
		if len(left) != 0 {
			t.Fatalf("still there: %v", left)
		}
	}
}

// The editor has ended and its directory is on its way out, with a lot in it, as the exit comes.
func TestAnExitWaitsForAPrivateDirectoryThatIsBeingRemoved(t *testing.T) {
	t.Cleanup(func() { scrubbed = false })
	dir, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	for n := range 3000 {
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(n)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed := make(chan struct{})
	go func() { remove(); close(removed) }()
	for deadline := time.Now().Add(20 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dir, "0")); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("it is not being removed")
		}
	}
	Scrub()
	if left, _ := filepath.Glob(dir + "*"); len(left) != 0 {
		t.Errorf("rta would have ended with %v still there", left)
	}
	<-removed
}

// The editor was opening it as the name of the directory went, and has it only now.
func TestAFileThatWasOnItsWayDoesNotKeepAPrivateDirectory(t *testing.T) {
	was := removeAll
	t.Cleanup(func() { removeAll = was })
	late := 0
	removeAll = func(dir string) error {
		if late++; late > 2 {
			return was(dir)
		}
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(late)), []byte("x"), 0o600); err != nil {
			return err
		}
		return os.Remove(dir)
	}
	dir, remove, err := PrivateDir("rta-test-")
	if err != nil {
		t.Fatal(err)
	}
	remove()
	left, _ := filepath.Glob(dir + "*")
	for _, dir := range left {
		_ = os.RemoveAll(dir)
	}
	if len(left) != 0 {
		t.Errorf("still there: %v", left)
	}
}
