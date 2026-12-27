package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"

	"github.com/this-is-tobi/rta/internal/editor"
	"github.com/this-is-tobi/rta/internal/shutdown"
)

// textEdit is the text of a box in the person's own editor, which Bubble Tea runs with the
// terminal given back until it ends.
//
// The widget has a key for this too, and it is not given it (textBox.Update). It opened what
// the area holds, so a Makefile was edited with spaces for its tabs. It knew $EDITOR and not
// $VISUAL, and nano where neither is set. It wrote what came back into every text box of the
// form, since its message does not say which one it is about. And an editor that is not on the
// machine was a key that did nothing.
type textEdit struct {
	box  textBox
	left string
}

func (e *textEdit) open() tea.Cmd { return tea.Exec(e, e.ended) }

// Run opens the editor and waits for it.
func (e *textEdit) Run() error {
	// Held until the directory is gone, so a process asked to stop lets the edit end before it
	// exits and leaves nothing of the text behind (internal/shutdown).
	defer shutdown.Hold()()
	dir, err := editor.PrivateDir("rta-text-")
	if err != nil {
		return fmt.Errorf("making a private directory to edit in: %w", err)
	}
	defer os.RemoveAll(dir)
	path, text := filepath.Join(dir, "text.md"), e.box.typed.whole()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("writing the text to edit: %w", err)
	}
	argv := editor.Command()
	if err := editor.Run(argv, path); err != nil {
		return fmt.Errorf("%s: %w", argv[0], err)
	}
	left, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading back what the editor wrote: %w", err)
	}
	e.left = areaText(string(left))
	if !strings.HasSuffix(text, "\n") {
		// An editor ends the last line whether or not it was ended, and a text opened and
		// left as it was is still the one that was there.
		e.left = strings.TrimSuffix(e.left, "\n")
	}
	return nil
}

// The editor has the terminal itself (editor.Start), and not what the program reads and draws
// through.
func (*textEdit) SetStdin(io.Reader)  {}
func (*textEdit) SetStdout(io.Writer) {}
func (*textEdit) SetStderr(io.Writer) {}

// ended is what the editor left, or why the box is as it was.
func (e *textEdit) ended(err error) tea.Msg {
	if err == nil {
		return editedMsg{box: e.box, text: e.left}
	}
	say := fmt.Sprintf("%v — the text is as it was", err)
	if exit := new(exec.ExitError); !errors.As(err, &exit) {
		say += "; $VISUAL or $EDITOR names the editor to open"
	}
	return boxRefusedMsg(say)
}

// editedMsg is the text a box is to hold from now on.
type editedMsg struct {
	box  textBox
	text string
}

// textEdited puts what the editor left in the box it was opened on.
func (m Model) textEdited(msg editedMsg) (tea.Model, tea.Cmd) {
	msg.box.typed.hold(msg.text)
	if area, ok := msg.box.Field.(*huh.Text); ok {
		area.Accessor(msg.box.typed)
	}
	if m.mode != modeForm || m.form == nil {
		return m, nil
	}
	return m.afterFormUpdate(nil)
}
